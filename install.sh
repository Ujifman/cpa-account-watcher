#!/usr/bin/env bash
# Install from a directory containing install.sh and account-watcher.so on Linux amd64 or arm64.
set -euo pipefail
umask 077

fail() { echo "Error: $*" >&2; exit 1; }
[[ $EUID == 0 ]] || fail 'Run sudo bash install.sh'
case "$(uname -sm)" in
    "Linux x86_64") arch=amd64 ;;
    "Linux aarch64"|"Linux arm64") arch=arm64 ;;
    *) fail 'Linux amd64 or arm64 is required' ;;
esac
lib=$(dirname "$(realpath "$0")")/account-watcher.so
[[ -s $lib ]] || fail "Missing library beside the installer: account-watcher.so"
python3 -I -c 'import yaml' 2>/dev/null || fail 'Install python3 and python3-yaml'
exec 9>/run/lock/cpa-account-watcher.lock
flock -n 9 || fail 'Another installation is in progress'

unit=${1:-cpa.service}
[[ $unit =~ ^[a-zA-Z0-9_][a-zA-Z0-9_@.-]*\.service$ ]] || fail 'Specify a service name ending in .service'
main_pid() { systemctl show "$unit" -p MainPID --value; }
pid=$(main_pid)
[[ $pid =~ ^[1-9][0-9]*$ ]] || fail "Start this service first: $unit"
owner=$(stat -c '%u:%g' "/proc/$pid")
drop=/etc/systemd/system/$unit.d/90-account-watcher.conf
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

# Inspect the running service without printing credentials.
cat >"$tmp/inspect_service.py" <<'PY'
import hashlib, os, sys
from pathlib import Path
import yaml

proc = Path('/proc') / sys.argv[1]
cwd = (proc / 'cwd').resolve(strict=True)
tmp = Path(__file__).parent
args = iter((proc / 'cmdline').read_bytes().decode().split('\0')[1:])
config = 'config.yaml'
for arg in args:
    if arg == '--':
        break
    flag, sep, value = arg.partition('=')
    if flag in ('-config', '--config'):
        config = (value if sep else next(args, '')) or config
config = (cwd / config).resolve(strict=True)
env = dict(s.split('=', 1) for s in (proc / 'environ').read_bytes().decode().split('\0') if '=' in s)

def service_path(value):
    value = value.strip()
    if value.startswith('~'):
        home = env.get('HOME')
        if not home:
            sys.exit('The CPA service needs HOME to expand ~ in directory paths.')
        value = os.path.join(home, value[1:].lstrip('/\\').replace('\\', '/'))
    return cwd / value

def parse(text):
    try:
        return yaml.safe_load(text), yaml.compose(text)
    except yaml.YAMLError:
        sys.exit('Could not parse YAML. Configuration unchanged.')

# Preserve formatting when inserting missing keys or updating flags.
def enable(text, path):
    cfg, node = parse(text)
    target = cfg
    for i, name in enumerate(path):
        if not isinstance(target, dict):
            sys.exit('Expected a mapping in CPA settings.')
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
            sys.exit('Check duplicate keys and YAML aliases in CPA settings.')
        node = matches[0]
        if i == len(path)-1:
            if target[name] is True:
                return text
            if target[name] is not False:
                sys.exit('The enabled flag must be true or false.')
            start, end, insert = node.start_mark.index, node.end_mark.index, 'true'
            new = True
            break
        target = target[name]
    # Copy only the changed branch to detect side effects through aliases.
    expected = cfg.copy()
    branch = expected
    for key in path[:i]:
        branch[key] = branch[key].copy()
        branch = branch[key]
    branch[name] = new
    result = text[:start] + insert + text[end:]
    if parse(result)[0] != expected:
        sys.exit('Unsafe YAML change. Check the configuration manually.')
    return result

source = config.read_bytes()
text = source.decode()
cfg, _ = parse(text)
if not isinstance(cfg, dict):
    sys.exit('Expected a CPA configuration mapping.')
plugins = cfg.get('plugins', {})
root = service_path((plugins.get('dir') or '').strip() or 'plugins')
configured = plugins.get('configs', {}).get('account-watcher', {}).get('data-dir')
automatic = service_path(configured) if configured and configured.strip() else root / 'data' / 'account-watcher'
override = env.get('ACCOUNT_WATCHER_DATA_DIR')
data = cwd / override if override else automatic

# Check the effective directory after installation.
if sys.argv[2] == 'verify':
    if str(config) != (tmp / 'config').read_text() or os.path.abspath(data) != sys.argv[3]:
        sys.exit('The service uses a different configuration or data directory.')
    sys.exit(0)

lib, arch = Path(sys.argv[2]), sys.argv[3]
machine = {'amd64': 62, 'arm64': 183}[arch]
binary = lib.read_bytes()
if not (binary.startswith(b'\x7fELF\x02\x01') and binary[16:20] == bytes([3, 0, machine, 0])
        and b'ACCOUNT_WATCHER_DATA_DIR' in binary):
    sys.exit(f'Expected the Account Watcher library for Linux {arch}.')
(tmp / 'digest').write_text(hashlib.sha256(source).hexdigest())
text = enable(text, ['plugins', 'enabled'])
text = enable(text, ['plugins', 'configs', 'account-watcher', 'enabled'])
text = enable(text, ['observability', 'usage', 'usage-statistics-enabled'])
if text != source.decode():
    (tmp / 'new').write_text(text)
for name, path in [('config', config), ('plugins', root), ('automatic', automatic), ('data', data)]:
    if any(ord(c) < 32 for c in str(path)):
        sys.exit('Invalid path.')
    (tmp / name).write_text(os.path.abspath(path))
PY
python3 -I "$tmp/inspect_service.py" "$pid" "$lib" "$arch"

config=$(<"$tmp/config")
dest=$(<"$tmp/plugins")/linux/$arch/account-watcher.so
default=$(<"$tmp/data")
automatic=$(<"$tmp/automatic")
echo "Service: $unit, configuration: $config"
echo "Library: $dest"
if [[ $default != "$automatic" ]]; then
    echo "Automatic data directory: $automatic"
    echo "Service override ACCOUNT_WATCHER_DATA_DIR: $default"
fi
printf 'Data directory ACCOUNT_WATCHER_DATA_DIR [Enter — %s]: ' "$default"
read -r data
data=${data:-$default}
[[ $data == /* ]] || fail 'Enter an absolute path'
data=$(realpath -ms -- "$data")
echo "Data directory: $data"
echo "Background monitoring key file: $data/connection.json"
for path in "$data" "$config"; do
    [[ $path != *[[:cntrl:]]* && $path != *'"'* && $path != *'\'* ]] || fail 'Unsupported characters in path'
done
for file in settings.json reports.json connection.json; do
    if [[ -e $default/$file && $default != "$data" && ! $default -ef $data ]]; then
        fail "Found existing data in $default: $file. Keep this path or migrate data while the service is stopped."
    fi
    [[ ! -L $data/$file ]] || fail "File $file is a symlink"
    if [[ -e $data/$file ]]; then
        python3 -I -c 'import json, sys
with open(sys.argv[1]) as f:
    sys.exit(not isinstance(json.load(f), dict))' "$data/$file" 2>/dev/null ||
            fail "Check the contents of $data/$file"
    fi
done
for path in "$dest" "$drop"; do
    [[ ! -L $path && ( ! -e $path || -f $path ) ]] || fail "Expected a regular file: $path"
done
if [[ -e $drop ]]; then
    grep -Fxq '# Managed by Account Watcher' "$drop" || fail "Refusing to overwrite custom file $drop"
    # Older installers wrote both variables. Preserve any manual additions by stopping here.
    if ! awk '
        $0 == "# Managed by Account Watcher" || $0 == "[Service]" || /^[[:space:]]*$/ { next }
        /^Environment="ACCOUNT_WATCHER_DEFAULT_URL=[^"]*"$/ && !seen_config++ { next }
        /^Environment="ACCOUNT_WATCHER_DATA_DIR=[^"]*"$/ && !seen_data++ { next }
        { exit 1 }
    ' "$drop"; then
        fail "Move custom settings to a separate systemd drop-in before updating $drop"
    fi
fi
# Keep a previous installer override, but do not copy an external setting into our drop-in.
managed=false
if [[ -f $drop ]] && grep -Fq 'Environment="ACCOUNT_WATCHER_DATA_DIR=' "$drop"; then
    managed=true
fi
if [[ $data == "$automatic" && $default != "$automatic" && $managed == false ]]; then
    fail 'Remove the external ACCOUNT_WATCHER_DATA_DIR setting before switching to automatic storage.'
fi
if [[ $data != "$automatic" && ( $data != "$default" || $managed == true ) ]]; then
    printf '# Managed by Account Watcher\n[Service]\nEnvironment="ACCOUNT_WATCHER_DATA_DIR=%s"\n' "${data//%/%%}" >"$tmp/env"
fi

# CPA reloads enabled plugins on a configuration change. Replacing a
# library at the same path or changing the process environment needs a restart.
hash=$(sha256sum <"$lib")
loaded() { grep -Fq "cliproxy-plugin-account-watcher-${hash:0:32}.so" "/proc/$1/maps" 2>/dev/null; }
change_env=false
if [[ -e $drop || -e $tmp/env ]] && ! cmp -s "$tmp/env" "$drop"; then change_env=true; fi
change_yaml=false
[[ ! -f $tmp/new ]] || change_yaml=true
if ! $change_env && ! $change_yaml && cmp -s "$lib" "$dest" && loaded "$pid"; then
    echo "Already installed and loaded. Data directory: $data"
    exit 0
fi
restart=true
if $change_yaml && ! $change_env && { [[ ! -e $dest ]] || cmp -s "$lib" "$dest"; }; then
    restart=false
fi
echo 'Account Watcher requires plugins and usage statistics. Missing settings will be enabled.'
if $restart; then
    printf 'Install and restart %s? [y/N] ' "$unit"
else
    printf 'Install and enable in CPA? Allow a restart if reload fails. [y/N] '
fi
read -r answer
[[ $answer =~ ^([Yy]|[Дд]|yes|да)$ ]] || exit 0
[[ $(main_pid) == "$pid" ]] || fail 'CPA process changed. Run the installer again.'
check_config() {
    local digest
    digest=$(sha256sum <"$config")
    [[ ${digest%% *} == "$(<"$tmp/digest")" ]] || fail 'Configuration changed. Run the installer again.'
}
check_config
(umask 022; mkdir -p -- "$(dirname "$dest")")
if [[ ! -d $data ]]; then
    (umask 022; mkdir -p -- "$(dirname "$data")")
    mkdir -- "$data"
    chown "$owner" "$data"
fi
if [[ ${owner%:*} != 0 ]]; then
    user=$(id -nu "${owner%:*}")
    runuser -u "$user" -- test -w "$data" || fail "Service cannot write to $data"
    for file in settings.json reports.json connection.json; do
        if [[ -e $data/$file ]]; then
            runuser -u "$user" -- test -r "$data/$file" || fail "Service cannot read $file"
        fi
    done
fi

# Keep replaced inodes open only until verification finishes. No backup files.
restore() {
    local file=$1 previous=/proc/self/fd/$2
    if [[ -f $previous ]]; then
        [[ $file -ef $previous ]] || cp -L --preserve=all --remove-destination -- "$previous" "$file"
    else
        rm -f -- "$file"
    fi
}
rollback() {
    trap - EXIT INT TERM
    set +e
    echo 'Installation interrupted. Restoring files.' >&2
    systemctl stop "$unit"
    if $change_yaml; then restore "$config" 6; fi
    restore "$dest" 7
    if $change_env; then restore "$drop" 8; fi
    if $change_env; then systemctl daemon-reload; fi
    systemctl start "$unit" || echo "Check $unit manually!" >&2
    rm -rf -- "$tmp"
    exit 1
}
trap 'exit 1' INT TERM
if $restart; then
    trap 'systemctl start "$unit"; rm -rf -- "$tmp"' EXIT
    systemctl stop "$unit"
fi
check_config
if $change_yaml; then
    exec 6<"$config"
    cp --attributes-only --preserve=all -- "$config" "$tmp/new"
fi
exec 7</dev/null 8</dev/null
if [[ -f $dest ]]; then exec 7<"$dest"; fi
if $change_env && [[ -f $drop ]]; then exec 8<"$drop"; fi
trap rollback EXIT
cmp -s "$lib" "$dest" || install -m 0644 "$lib" "$dest"
# Publish the library before enabling it so CPA can discover it on reload.
if $change_yaml; then mv -fT -- "$tmp/new" "$config"; fi
if $change_env; then
    if [[ -f $tmp/env ]]; then
        install -D -m 0644 "$tmp/env" "$drop"
    else
        rm -- "$drop"
    fi
    systemctl daemon-reload
fi

wait_loaded() {
    local i
    for ((i=0; i<$1; i++)); do
        pid=$(main_pid)
        if [[ $pid != 0 ]] && loaded "$pid"; then return 0; fi
        sleep 1
    done
    return 1
}
if ! $restart && wait_loaded 5; then
    echo 'CPA loaded the plugin without restarting.'
else
    if $restart; then
        systemctl start "$unit"
    else
        echo 'CPA did not load the plugin on configuration reload. Restarting.'
        systemctl restart "$unit"
    fi
    wait_loaded 30 || fail 'CPA did not load the expected library'
fi
python3 -I "$tmp/inspect_service.py" "$pid" verify "$data"
trap 'rm -rf -- "$tmp"' EXIT
echo "Account Watcher loaded. Data directory: $data"
[[ -f $data/connection.json ]] || echo 'Open Account Watcher → Settings → Use sign-in key to enable background monitoring.'
