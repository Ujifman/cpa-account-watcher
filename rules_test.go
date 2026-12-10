package main

import (
	"fmt"
	"math"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFailureWindow(t *testing.T) {
	r := newRules()
	base := time.Unix(1_000, 0)
	window := 10 * time.Second
	tests := []struct {
		name, account, id string
		now, at           time.Duration
		count             int
		alert             bool
	}{
		{"левая граница исключена", "a", "edge", 10, 0, 0, false},
		{"правая граница включена", "a", "one", 10, 10, 1, false},
		{"будущая ошибка", "a", "future", 10, 11, 1, false},
		{"дубль с другим временем не обновляет запись", "a", "one", 11, 11, 1, false},
		{"событие без ID", "a", "", 11, 11, 1, false},
		{"событие без аккаунта", "", "two", 11, 11, 0, false},
		{"тот же ID в другом аккаунте", "b", "one", 11, 11, 1, false},
		{"пришло не по порядку, но внутри окна", "a", "two", 11, 2, 2, true},
		{"более ранние часы вызова не сдвигают окно назад", "a", "stale", 10, 1, 2, false},
		{"дубль события, пришедшего не по порядку", "a", "two", 11, 11, 2, false},
		{"выше порога без повтора", "a", "three", 11, 11, 3, false},
		{"устаревшее событие не считается", "a", "old", 12, 1, 2, false},
		{"после истечения окна порог пересечён снова", "a", "four", 20, 20, 2, true},
		{"другой аккаунт достигает своего порога", "b", "two", 20, 20, 2, true},
		{"без новых ошибок окно пустеет", "a", "", 30, 30, 0, false},
		{"запоздавший вызов не восстанавливает пустое окно", "a", "late", 20, 20, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			count, alert := r.failure(base.Add(tt.now*time.Second), tt.account, tt.id, base.Add(tt.at*time.Second), 2, window)
			if count != tt.count || alert != tt.alert {
				t.Fatalf("failure = (%d, %t), ожидалось (%d, %t)", count, alert, tt.count, tt.alert)
			}
		})
	}
}

func TestFailureRejectsInvalidInput(t *testing.T) {
	r := newRules()
	now := time.Unix(1_000, 0)
	for _, tt := range []struct {
		now, at   time.Time
		threshold int
		window    time.Duration
	}{
		{time.Time{}, now, 1, time.Minute},
		{now, time.Time{}, 1, time.Minute},
		{now, now, 0, time.Minute},
		{now, now, 1, 0},
	} {
		if count, alert := r.failure(tt.now, "a", "one", tt.at, tt.threshold, tt.window); count != 0 || alert {
			t.Fatalf("некорректный вход %+v дал (%d, %t)", tt, count, alert)
		}
	}
	if count, alert := r.failure(now, "a", "one", now, 1, time.Minute); count != 1 || !alert {
		t.Fatalf("корректный вход дал (%d, %t)", count, alert)
	}
}

func TestPauseTransitions(t *testing.T) {
	r := newRules()
	on, off := true, false
	tests := []struct {
		account string
		paused  *bool
		alert   bool
	}{
		{"", &on, false},
		{"a", nil, false},
		{"a", &off, false},
		{"a", &on, true},
		{"a", &on, false},
		{"a", nil, false},
		{"a", &on, false},
		{"b", &on, true},
		{"a", &off, false},
		{"b", &on, false},
		{"a", &on, true},
	}
	for i, tt := range tests {
		if got := r.pause(tt.account, tt.paused); got != tt.alert {
			t.Errorf("замер %d: pause = %t, ожидалось %t", i, got, tt.alert)
		}
	}
}

func TestQuotaThresholdsByAccountAndWindow(t *testing.T) {
	r := newRules()
	base := time.Unix(1_000, 0)
	thresholds := []int{20, 0, 10, 30}
	tests := []struct {
		name, account, window string
		remaining             float64
		want                  []int
	}{
		{"первый замер", "a", "day", 35, nil},
		{"первый замер уже ниже порогов", "a", "week", 8, nil},
		{"другой аккаунт", "b", "day", 30, nil},
		{"пересечение нескольких порогов", "a", "day", 8, []int{30, 20, 10}},
		{"новый замер ниже тех же порогов", "a", "day", 7, nil},
		{"порог 0 означает исчерпание", "a", "day", 0, []int{0}},
		{"повтор 0 не уведомляет", "a", "day", 0, nil},
		{"равенство порогу не взводит его повторно", "b", "day", 29, nil},
		{"рост не создаёт уведомления", "a", "day", 21, nil},
		{"снижение ровно до порога", "a", "day", 20, []int{20}},
		{"пройдены только пороги, выше которых остаток поднялся", "a", "day", 0, []int{10, 0}},
		{"независимое исчерпание длинного окна", "a", "week", 0, []int{0}},
		{"независимое пересечение у второго аккаунта", "b", "day", 18, []int{20}},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := r.quota(tt.account, tt.window, tt.remaining, base.Add(time.Duration(i)*time.Second), time.Time{}, thresholds)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("quota = %v, ожидалось %v", got, tt.want)
			}
		})
	}
	if want := []int{20, 0, 10, 30}; !reflect.DeepEqual(thresholds, want) {
		t.Fatalf("настройки порогов изменились: %v", thresholds)
	}
}

func TestQuotaFreshnessAndReset(t *testing.T) {
	r := newRules()
	base := time.Unix(1_000, 0)
	at := func(seconds int) time.Time { return base.Add(time.Duration(seconds) * time.Second) }
	tests := []struct {
		name             string
		remaining        float64
		observed, resets int
		want             []int
	}{
		{"база первого цикла", 40, 1, 10, nil},
		{"неизвестный остаток", math.NaN(), 2, 10, nil},
		{"отрицательный остаток", -1, 2, 10, nil},
		{"выброс выше 100", 101, 2, 10, nil},
		{"бесконечность", math.Inf(1), 2, 10, nil},
		{"без resetAt сохраняется граница уже известного цикла", 20, 3, 0, []int{30}},
		{"старый замер не восстанавливает остаток", 90, 2, 10, nil},
		{"равное время не перезаписывает остаток", 90, 3, 10, nil},
		{"неизвестный после срабатывания", math.NaN(), 4, 10, nil},
		{"не было ложного восстановления", 19, 5, 10, nil},
		{"замер в момент сброса относится к истёкшему циклу", 0, 10, 10, nil},
		{"просроченный цикл не считается исчерпанным", 0, 11, 10, nil},
		{"свежий замер нового цикла на границе", 60, 10, 20, nil},
		{"порог снова пересечён в новом цикле", 10, 12, 20, []int{30}},
		{"рост в том же цикле", 60, 13, 20, nil},
		{"первое чтение нового цикла не сравнивается с предыдущим", 5, 20, 30, nil},
		{"восстановление в новом цикле", 40, 21, 30, nil},
		{"новый переход после восстановления", 30, 22, 30, []int{30}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reset time.Time
			if tt.resets != 0 {
				reset = at(tt.resets)
			}
			got := r.quota("a", "day", tt.remaining, at(tt.observed), reset, []int{30})
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("quota = %v, ожидалось %v", got, tt.want)
			}
		})
	}
}

func TestValidateThresholds(t *testing.T) {
	tests := []struct {
		values []int
		ok     bool
	}{
		{nil, true},
		{[]int{20, 10, 30}, true},
		{[]int{100, 8, 7, 6, 5, 4, 3, 2, 1, 0}, true},
		{[]int{100, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0}, false},
		{[]int{20, 10, 20}, false},
		{[]int{-1}, false},
		{[]int{101}, false},
	}
	for _, tt := range tests {
		if err := validateThresholds(tt.values); (err == nil) != tt.ok {
			t.Errorf("validateThresholds(%v) = %v, допустимы: %t", tt.values, err, tt.ok)
		}
	}
}

func TestRulesConcurrent(t *testing.T) {
	r := newRules()
	now := time.Unix(1_000, 0)
	on := true
	thresholds := []int{30}
	r.quota("a", "day", 100, now.Add(-time.Second), time.Time{}, thresholds)
	var failureAlerts, pauseAlerts, quotaAlerts int32
	var wg sync.WaitGroup

	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, alert := r.failure(now, "a", id, now, 4, time.Minute); alert {
				atomic.AddInt32(&failureAlerts, 1)
			}
			if r.pause("a", &on) {
				atomic.AddInt32(&pauseAlerts, 1)
			}
			if len(r.quota("a", "day", 0, now, time.Time{}, thresholds)) != 0 {
				atomic.AddInt32(&quotaAlerts, 1)
			}
		}(fmt.Sprint(i % 8))
	}
	wg.Wait()
	count, alert := r.failure(now, "a", "0", now, 4, time.Minute)
	if count != 8 || alert || failureAlerts != 1 || pauseAlerts != 1 || quotaAlerts != 1 {
		t.Fatalf("счётчик = %d, повтор = %t, уведомления ошибок/паузы/квот = %d/%d/%d",
			count, alert, failureAlerts, pauseAlerts, quotaAlerts)
	}
}
