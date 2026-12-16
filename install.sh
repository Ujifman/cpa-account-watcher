#!/usr/bin/env bash
# Установка из каталога с install.sh и account-watcher.so на Linux amd64 и arm64.
set -euo pipefail
umask 077

fail() { echo "Ошибка: $*" >&2; exit 1; }
[[ $EUID == 0 ]] || fail 'Запустите sudo bash install.sh'
case "$(uname -sm)" in
    "Linux x86_64") arch=amd64 ;;
    "Linux aarch64"|"Linux arm64") arch=arm64 ;;
    *) fail 'Нужен Linux amd64 или arm64' ;;
esac
lib=$(dirname "$(realpath "$0")")/account-watcher.so
[[ -s $lib ]] || fail "Рядом со скриптом нужен account-watcher.so"
python3 -I -c 'import yaml' 2>/dev/null || fail 'Нужны python3 и python3-yaml'
exec 9>/run/lock/cpa-account-watcher.lock
flock -n 9 || fail 'Установка уже выполняется'

unit=${1:-cpa.service}
[[ $unit =~ ^[a-zA-Z0-9_][a-zA-Z0-9_@.-]*\.service$ ]] || fail 'Укажите имя службы с .service'
main_pid() { systemctl show "$unit" -p MainPID --value; }
pid=$(main_pid)
[[ $pid =~ ^[1-9][0-9]*$ ]] || fail "Сначала запустите $unit"
cwd=$(readlink -e "/proc/$pid/cwd")
owner=$(stat -c '%u:%g' "/proc/$pid")
drop=/etc/systemd/system/$unit.d/90-account-watcher.conf
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

# Не выводим ключи и содержимое YAML.
cp -- "$lib" "$tmp/account-watcher.so"
lib=$tmp/account-watcher.so
python3 -I - "$pid" "$cwd" "$tmp" "$lib" "$arch" <<'PY'
import ipaddress
import os, sys
from pathlib import Path
import yaml

proc = Path('/proc') / sys.argv[1]
cwd, tmp, lib = map(Path, sys.argv[2:5])
arch = sys.argv[5]
machine = {'amd64': 62, 'arm64': 183}[arch]
binary = lib.read_bytes()
if not (binary.startswith(b'\x7fELF\x02\x01') and binary[16:20] == bytes([3, 0, machine, 0])
        and b'ACCOUNT_WATCHER_DATA_DIR' in binary):
    sys.exit(f'Нужна библиотека Account Watcher для Linux {arch}.')
args = (proc / 'cmdline').read_bytes().decode().split('\0')
config = 'config.yaml'
for i, arg in enumerate(args):
    flag, sep, value = arg.partition('=')
    if flag in ('-config', '--config'):
        config = value if sep else args[i+1]
config = (cwd / config).resolve(strict=True)
env = dict(s.split('=', 1) for s in (proc / 'environ').read_bytes().decode().split('\0') if '=' in s)
data = env.get('ACCOUNT_WATCHER_DATA_DIR')
if not data:
    # Без переменной сам плагин ищет настройки относительно рабочего каталога CPA.
    legacy = cwd / 'plugins/data/account-watcher'
    files = ('settings.json', 'reports.json', 'connection.json')
    data = legacy if any((legacy / name).exists() for name in files) else '/opt/cpa/plugins/data/account-watcher'

def parse(text):
    try:
        return yaml.safe_load(text), yaml.compose(text)
    except yaml.YAMLError:
        sys.exit('Не удалось разобрать YAML. Конфигурация не изменена.')

# Для обычных секций меняем только флаги и добавляем недостающие строки.
def enable(text, path):
    cfg, node = parse(text)
    target = cfg
    for i, name in enumerate(path):
        if not isinstance(target, dict):
            sys.exit('Ожидался словарь в секции настроек CPA.')
        if name not in target:
            new = True
            for key in reversed(path[i+1:]):
                new = {key: new}
            if node.flow_style:
                start, end = node.start_mark.index, node.end_mark.index
                insert = yaml.safe_dump({**target, name: new}, default_flow_style=True, width=10**6).strip()
            else:
                col = node.start_mark.column
                start = end = node.start_mark.index - col
                insert = ''.join(' '*col + line for line in yaml.safe_dump({name: new}).splitlines(True))
            break
        matches = [v for k, v in node.value if k.value == name]
        if len(matches) != 1:
            sys.exit('Проверьте дубликаты и YAML-ссылки в секции настроек CPA.')
        node = matches[0]
        if i == len(path)-1:
            if target[name] is True:
                return text
            if target[name] is not False:
                sys.exit('Флаг enabled должен иметь значение true или false.')
            start, end, insert = node.start_mark.index, node.end_mark.index, 'true'
            new = True
            break
        target = target[name]
    # Копируем только изменённую ветку, чтобы заметить побочные правки через YAML-ссылки.
    expected = cfg.copy()
    branch = expected
    for key in path[:i]:
        branch[key] = branch[key].copy()
        branch = branch[key]
    branch[name] = new
    result = text[:start] + insert + text[end:]
    if parse(result)[0] != expected:
        sys.exit('Небезопасное изменение YAML. Проверьте конфигурацию вручную.')
    return result

source = config.read_bytes()
(tmp / 'original').write_bytes(source)
text = source.decode()
cfg, _ = parse(text)
if not isinstance(cfg, dict):
    sys.exit('Ожидался словарь конфигурации CPA.')
text = enable(text, ['plugins', 'enabled'])
text = enable(text, ['plugins', 'configs', 'account-watcher', 'enabled'])
text = enable(text, ['observability', 'usage', 'usage-statistics-enabled'])
server = cfg.get('server') or {}
port = int(server.get('port', cfg.get('port', 8317)))
tls = server.get('tls', cfg.get('tls')) or {}
scheme = 'https' if tls.get('enable') else 'http'
host = server.get('host', cfg.get('host', '')) or ''
if host != 'localhost':
    try:
        address = ipaddress.ip_address(host)
    except ValueError:
        address = ipaddress.ip_address('127.0.0.1')
    if getattr(address, 'scope_id', None):
        sys.exit('Адрес CPA с идентификатором зоны IPv6 не поддерживается.')
    if address.is_unspecified:
        address = ipaddress.ip_address('::1' if address.version == 6 else '127.0.0.1')
    host = f'[{address}]' if address.version == 6 else str(address)
(tmp / 'url').write_text(f'{scheme}://{host}:{port}')
plugins = cfg.get('plugins', {}).get('dir') or 'plugins'
(tmp / 'new').write_text(text)
for name, path in [('config', config), ('plugins', cwd / plugins), ('data', cwd / data)]:
    if any(ord(c) < 32 for c in str(path)):
        sys.exit('Недопустимый путь.')
    (tmp / name).write_text(os.path.abspath(path))
PY

config=$(<"$tmp/config")
dest=$(<"$tmp/plugins")/linux/$arch/account-watcher.so
default=$(<"$tmp/data")
address=$(<"$tmp/url")
echo "Локальный адрес Management API по конфигурации CPA: $address"
echo "Служба: $unit, конфигурация: $config"
echo "Библиотека: $dest"
printf 'Каталог данных ACCOUNT_WATCHER_DATA_DIR [Enter — %s]: ' "$default"
read -r data
data=${data:-$default}
[[ $data == /* ]] || fail 'Введите абсолютный путь'
data=$(realpath -ms -- "$data")
echo "Каталог данных: $data"
echo "Файл ключа фонового мониторинга: $data/connection.json"
for path in "$data" "$config"; do
    [[ $path != *[[:cntrl:]]* && $path != *'"'* && $path != *'\'* ]] || fail 'Недопустимые символы пути'
done
for file in settings.json reports.json connection.json; do
    if [[ -e $default/$file && $default != "$data" && ! $default -ef $data ]]; then
        fail "В $default уже есть $file. Сохраните путь или перенесите данные при остановленной службе."
    fi
    [[ ! -L $data/$file ]] || fail "Файл $file является символической ссылкой"
    if [[ -e $data/$file ]]; then
        python3 -I -c 'import json, sys
with open(sys.argv[1]) as f:
    sys.exit(not isinstance(json.load(f), dict))' "$data/$file" 2>/dev/null ||
            fail "Проверьте содержимое $data/$file"
    fi
done
for path in "$dest" "$drop"; do
    [[ ! -L $path && ( ! -e $path || -f $path ) ]] || fail "Ожидался обычный файл: $path"
done
if [[ -e $drop ]]; then
    grep -Fxq '# Managed by Account Watcher' "$drop" || fail "Файл $drop создан вручную"
fi
cat >"$tmp/env" <<EOF
# Managed by Account Watcher
[Service]
Environment="ACCOUNT_WATCHER_DEFAULT_URL=$address"
Environment="ACCOUNT_WATCHER_DATA_DIR=${data//%/%%}"
EOF

echo 'Будут включены plugins.enabled, plugins.configs.account-watcher.enabled и observability.usage.usage-statistics-enabled.'
printf 'Установить и перезапустить %s? [y/N] ' "$unit"
read -r answer
[[ $answer =~ ^([Yy]|[Дд]|yes|да)$ ]] || exit 0
[[ $(main_pid) == "$pid" ]] || fail 'Процесс CPA сменился. Запустите установку заново.'
cmp -s "$config" "$tmp/original" || fail 'Конфигурация изменилась. Повторите установку.'
mkdir -p /var/backups
backup=$(mktemp -d /var/backups/account-watcher.XXXXXXXX)
echo "Резервная копия: $backup"
cp -a -- "$config" "$backup/config.yaml"
[[ ! -e $dest ]] || cp -a -- "$dest" "$backup/account-watcher.so"
[[ ! -e $drop ]] || cp -a -- "$drop" "$backup/90-account-watcher.conf"
printf '%s\n' "$config" "$dest" "$drop" "$data" >"$backup/paths"
(umask 022; mkdir -p -- "$(dirname "$dest")" "$(dirname "$drop")")
if [[ ! -d $data ]]; then
    (umask 022; mkdir -p -- "$(dirname "$data")")
    mkdir -- "$data"
    chown "$owner" "$data"
fi
if [[ ${owner%:*} != 0 ]]; then
    user=$(id -nu "${owner%:*}")
    runuser -u "$user" -- test -w "$data" || fail "У службы нет доступа на запись в $data"
    for file in settings.json reports.json connection.json; do
        if [[ -e $data/$file ]]; then
            runuser -u "$user" -- test -r "$data/$file" || fail "Служба не может прочитать $file"
        fi
    done
fi

rollback() {
    trap - EXIT INT TERM
    set +e
    echo "Установка прервана, восстанавливаю файлы из $backup" >&2
    systemctl stop "$unit"
    cp -a -- "$backup/config.yaml" "$config"
    for file in "$dest" "$drop"; do
        if [[ -f $backup/${file##*/} ]]; then
            cp -a -- "$backup/${file##*/}" "$file"
        else
            rm -f -- "$file"
        fi
    done
    systemctl daemon-reload && systemctl start "$unit" || echo "Проверьте $unit вручную!" >&2
    rm -rf -- "$tmp"
    exit 1
}
trap 'exit 1' INT TERM
trap 'systemctl start "$unit"; rm -rf -- "$tmp"' EXIT
systemctl stop "$unit"
if ! cmp -s "$config" "$tmp/original"; then
    fail 'CPA изменил конфигурацию при остановке. Повторите установку.'
fi
trap rollback EXIT
cmp -s "$tmp/new" "$config" || cat "$tmp/new" >"$config"
install -m 0644 "$lib" "$dest"
install -m 0644 "$tmp/env" "$drop"
systemctl daemon-reload
systemctl start "$unit"
hash=$(sha256sum <"$lib")
for i in {1..30}; do
    pid=$(main_pid)
    if [[ $pid != 0 ]] && grep -Fq "cliproxy-plugin-account-watcher-${hash:0:32}.so" "/proc/$pid/maps" 2>/dev/null &&
        grep -Fzxq "ACCOUNT_WATCHER_DATA_DIR=$data" "/proc/$pid/environ"; then
        trap 'rm -rf -- "$tmp"' EXIT
        echo "Account Watcher загружен. Каталог настроек: $data"
        if [[ ! -f $data/connection.json ]]; then
            echo 'Если ключ не задан в окружении службы, откройте Account Watcher → Настройки → Использовать ключ входа.'
        fi
        exit 0
    fi
    sleep 1
done
fail 'CPA не загрузил ожидаемую библиотеку или переменные окружения'
