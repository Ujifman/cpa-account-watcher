package main

import (
	_ "embed"
	"os"
	"strings"
)

// Scheduled messages have no browser session. Keep Russian for existing installations.
var notificationLanguage = languageIndex(os.Getenv("ACCOUNT_WATCHER_LANGUAGE"))
var languages = [...]string{"ru", "en", "zh-CN", "zh-TW", "vi", "ko", "tr"}

func languageIndex(tag string) int {
	tag = strings.ReplaceAll(strings.TrimSpace(tag), "_", "-")
	for i, lang := range languages {
		if strings.EqualFold(tag, lang) {
			return i
		}
	}
	if tag == "" {
		return 0
	}
	return 1
}

//go:embed report-SC.ttf
var simplified []byte

//go:embed report-TC.ttf
var traditional []byte

//go:embed report-KR.ttf
var korean []byte

func reportFont(data []byte) []byte {
	switch languages[notificationLanguage] {
	case "zh-CN":
		return simplified
	case "zh-TW":
		return traditional
	case "ko", "vi":
		return korean
	}
	return data
}

// Columns match languages. The order of format arguments is identical in each column.
var messages = map[string][len(languages)]string{
	"noData":        {"Нет данных", "No data", "无数据", "無資料", "Không có dữ liệu", "데이터 없음", "Veri yok"},
	"paused":        {"Модели на паузе · %d", "Paused · %d", "已暂停 · %d", "已暫停 · %d", "Tạm dừng · %d", "일시 중지 · %d", "Duraklatıldı · %d"},
	"pauseNA":       {"Паузы: нет данных", "Pauses unknown", "暂停状态未知", "暫停狀態未知", "Chưa rõ tạm dừng", "중지 상태 불명", "Duraklama bilinmiyor"},
	"pausedUnknown": {"На паузе %d · неизвестно %d", "Paused %d · unknown %d", "暂停 %d · 未知 %d", "暫停 %d · 未知 %d", "Dừng %d · chưa rõ %d", "중지 %d · 불명 %d", "Duraklatılan %d · belirsiz %d"},
	"accounts":      {"Аккаунтов %d", "Accounts %d", "账号 %d", "帳號 %d", "Tài khoản %d", "계정 %d", "Hesap %d"},
	"noQuota":       {"Квоты: н/д · %d", "No quota data · %d", "无配额数据 · %d", "無配額資料 · %d", "Thiếu hạn mức · %d", "할당량 미상 · %d", "Kota belirsiz · %d"},
	"summary":       {"Аккаунтов %d · доступно %d · недоступно %d · статус неизвестен %d · без квот %d", "Accounts %d · available %d · unavailable %d · unknown %d · no quota data %d", "账号 %d · 可用 %d · 不可用 %d · 未知 %d · 无配额数据 %d", "帳號 %d · 可用 %d · 無法使用 %d · 未知 %d · 無配額資料 %d", "Tài khoản %d · khả dụng %d · không khả dụng %d · chưa rõ %d · thiếu hạn mức %d", "계정 %d · 사용 가능 %d · 사용 불가 %d · 불명 %d · 할당량 미상 %d", "Hesap %d · kullanılabilir %d · kullanılamaz %d · bilinmeyen %d · kota verisi yok %d"},
	"failed":        {"Не удалось получить данные", "Could not retrieve data", "无法获取数据", "無法取得資料", "Không thể lấy dữ liệu", "데이터를 가져올 수 없습니다", "Veriler alınamadı"},
	"empty":         {"Аккаунты не найдены", "No accounts found", "未找到账号", "找不到帳號", "Không tìm thấy tài khoản", "계정 없음", "Hesap bulunamadı"},
	"part":          {"Часть %d/%d", "Part %d/%d", "第 %d/%d 部分", "第 %d/%d 部分", "Phần %d/%d", "%d/%d부", "Bölüm %d/%d"},
	"unknown":       {"Неизвестно", "Unknown", "未知", "未知", "Chưa rõ", "알 수 없음", "Bilinmiyor"},
	"available":     {"Доступен", "Available", "可用", "可用", "Khả dụng", "사용 가능", "Kullanılabilir"},
	"unavailable":   {"Недоступен", "Unavailable", "不可用", "無法使用", "Không khả dụng", "사용 불가", "Kullanılamaz"},
	"pauseUnknown":  {" · паузы неизвестны", " · pauses unknown", " · 暂停状态未知", " · 暫停狀態未知", " · chưa rõ tạm dừng", " · 중지 상태 불명", " · duraklama belirsiz"},
	"noPauses":      {" · пауз нет", " · no pauses", " · 未暂停", " · 未暫停", " · không tạm dừng", " · 중지 없음", " · duraklama yok"},
	"modelPause":    {" · модели на паузе", " · models paused", " · 模型已暂停", " · 模型已暫停", " · mô hình tạm dừng", " · 모델 일시 중지", " · modeller duraklatıldı"},
	"missing":       {"Квоты не получены · Нет данных", "Quotas unavailable · No data", "无法获取配额 · 无数据", "無法取得配額 · 無資料", "Không thể lấy hạn mức · Không có dữ liệu", "할당량을 가져올 수 없음 · 데이터 없음", "Kota alınamadı · Veri yok"},
	"untitled":      {"Без названия", "Untitled", "未命名", "未命名", "Chưa đặt tên", "제목 없음", "Başlıksız"},
	"reset":         {"Сброс ", "Reset ", "重置 ", "重設 ", "Đặt lại ", "초기화 ", "Sıfırlama "},
	"left":          {" осталось", " left", " 剩余", " 剩餘", " còn lại", " 남음", " kaldı"},
	"until":         {" · через ", " · in ", " · 距重置 ", " · 距重設 ", " · sau ", " · 남은 시간 ", " · kalan "},
	"billing":       {"Следующая оплата", "Next payment", "下次付款", "下次付款", "Thanh toán tiếp theo", "다음 결제", "Sonraki ödeme"},
	"active":        {"Подписка активна до", "Subscription valid until", "订阅有效期至", "訂閱有效期限", "Thuê bao có hiệu lực đến", "구독 만료일", "Abonelik bitişi"},
	"minute":        {"<1 мин", "<1 min", "<1 分钟", "<1 分鐘", "<1 phút", "<1분", "<1 dk"},
	"minutes":       {"%d мин", "%d min", "%d 分钟", "%d 分鐘", "%d phút", "%d분", "%d dk"},
	"hours":         {"%d ч %02d мин", "%d h %02d min", "%d 小时 %02d 分钟", "%d 小時 %02d 分鐘", "%d giờ %02d phút", "%d시간 %02d분", "%d sa %02d dk"},
	"days":          {"%d д %d ч", "%d d %d h", "%d 天 %d 小时", "%d 天 %d 小時", "%d ngày %d giờ", "%d일 %d시간", "%d gün %d sa"},
	"title":         {"Сводка по аккаунтам", "Account summary", "账号摘要", "帳號摘要", "Tổng hợp tài khoản", "계정 요약", "Hesap özeti"},
	"provider":      {"Провайдер неизвестен", "Unknown provider", "未知提供商", "未知供應商", "Chưa rõ nhà cung cấp", "공급자 불명", "Sağlayıcı bilinmiyor"},
	"plan":          {"Тариф неизвестен", "Unknown plan", "未知套餐", "未知方案", "Chưa rõ gói", "요금제 불명", "Plan bilinmiyor"},
	"continued":     {"Продолжение", "Continued", "续", "續", "Tiếp theo", "계속", "Devamı"},
	"anonymous":     {"Без имени", "Unnamed", "未命名", "未命名", "Chưa đặt tên", "이름 없음", "Adsız"},
	"monthly":       {"Месячный лимит", "Monthly limit", "每月限额", "每月限額", "Hạn mức tháng", "월간 한도", "Aylık sınır"},
	"weekly":        {"Недельный лимит", "Weekly limit", "每周限额", "每週限額", "Hạn mức tuần", "주간 한도", "Haftalık sınır"},
	"daily":         {"Суточный лимит", "Daily limit", "每日限额", "每日限額", "Hạn mức ngày", "일일 한도", "Günlük sınır"},
	"fiveHours":     {"Лимит на 5 часов", "5-hour limit", "5 小时限额", "5 小時限額", "Hạn mức 5 giờ", "5시간 한도", "5 saatlik sınır"},
	"window":        {"Окно %d", "Window %d", "窗口 %d", "時段 %d", "Khung %d", "구간 %d", "Aralık %d"},
	"aliasWindow":   {"%s · окно %d", "%s · window %d", "%s · 窗口 %d", "%s · 時段 %d", "%s · khung %d", "%s · 구간 %d", "%s · aralık %d"},
	"group":         {"Группа %d / %s", "Group %d / %s", "组 %d / %s", "群組 %d / %s", "Nhóm %d / %s", "그룹 %d / %s", "Grup %d / %s"},
	"review":        {"Ревью / ", "Review / ", "审查 / ", "審查 / ", "Đánh giá / ", "검토 / ", "İnceleme / "},
	"extra":         {"Доп. группа %d / ", "Additional group %d / ", "附加组 %d / ", "其他群組 %d / ", "Nhóm bổ sung %d / ", "추가 그룹 %d / ", "Ek grup %d / "},
	"unknownName":   {"Аккаунт с неизвестным именем", "Unnamed account", "未命名账号", "未命名帳號", "Tài khoản chưa đặt tên", "이름 없는 계정", "Adsız hesap"},
	"account":       {"Аккаунт ", "Account ", "账号 ", "帳號 ", "Tài khoản ", "계정 ", "Hesap "},
	"errors":        {"%s: %d ошибок за %s (порог %d).", "%s: %d errors in %s (threshold %d).", "%s：%d 次错误，时间范围 %s（阈值 %d）。", "%s：%d 次錯誤，時間範圍 %s（門檻 %d）。", "%s: %d lỗi trong %s (ngưỡng %d).", "%s: 오류 %d건, 기간 %s (기준 %d).", "%s: %d hata, süre %s (eşik %d)."},
	"cooldown":      {"%s: хотя бы одна модель временно недоступна.", "%s: at least one model is temporarily unavailable.", "%s：至少一个模型暂时不可用。", "%s：至少一個模型暫時無法使用。", "%s: ít nhất một mô hình tạm thời không khả dụng.", "%s: 하나 이상의 모델을 일시적으로 사용할 수 없습니다.", "%s: En az bir model geçici olarak kullanılamıyor."},
	"threshold":     {"%s — %s: осталось %.2f%%, достигнуты пороги %v%%.", "%s — %s: %.2f%% left, thresholds reached %v%%.", "%s — %s：剩余 %.2f%%，已达到阈值 %v%%。", "%s — %s：剩餘 %.2f%%，已達門檻 %v%%。", "%s — %s: còn %.2f%%, đạt ngưỡng %v%%.", "%s — %s: %.2f%% 남음, 기준 %v%% 도달.", "%s — %s: %.2f%% kaldı, eşikler %v%%."},
	"test":          {"Тест Account Watcher", "Account Watcher test", "Account Watcher 测试", "Account Watcher 測試", "Kiểm tra Account Watcher", "Account Watcher 테스트", "Account Watcher testi"},
	"found":         {"Найдены аккаунты:", "Accounts found:", "找到以下账号：", "找到以下帳號：", "Đã tìm thấy tài khoản:", "찾은 계정:", "Bulunan hesaplar:"},
	"readFailed":    {"Не удалось прочитать список аккаунтов.", "Could not read the account list.", "无法读取账号列表。", "無法讀取帳號清單。", "Không thể đọc danh sách tài khoản.", "계정 목록을 읽을 수 없습니다.", "Hesap listesi okunamadı."},
}

func messageText(key string) string {
	return messages[key][notificationLanguage]
}
