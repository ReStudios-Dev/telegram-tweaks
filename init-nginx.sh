#!/usr/bin/env bash
# Установка на сервер (Ubuntu/Debian): приложение в Docker, nginx и сертификат Let's Encrypt.
#
#     sudo ./init-nginx.sh
#
# Можно запускать повторно: .env и сертификат сохраняются, приложение пересобирается.
set -euo pipefail

say()  { printf '\n\033[1m%s\033[0m\n' "$*"; }
die()  { printf '\033[31mОшибка: %s\033[0m\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "нужны права root: sudo $0"
command -v apt-get >/dev/null || die "скрипт рассчитан на Ubuntu или Debian"
command -v docker >/dev/null || die "Docker не установлен: https://docs.docker.com/engine/install/"
docker compose version >/dev/null 2>&1 || die "нужен плагин Docker Compose: https://docs.docker.com/compose/install/linux/"

# --- Вопросы -----------------------------------------------------------------

read -rp "Домен (например, tweaks.example.com): " domain
domain=${domain#http://}; domain=${domain#https://}; domain=${domain%%/*}
domain=$(printf %s "$domain" | tr '[:upper:]' '[:lower:]')
[[ $domain =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9-]{2,}$ ]] || die "неверный домен: '$domain'"

default_compose=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/docker-compose.yml
read -rp "Путь к docker-compose.yml [$default_compose]: " compose
compose=${compose:-$default_compose}
[ -d "$compose" ] && compose=${compose%/}/docker-compose.yml
[ -f "$compose" ] || die "файл не найден: $compose"
dir=$(cd "$(dirname "$compose")" && pwd)
compose=$dir/$(basename "$compose")

read -rp "Email для Let's Encrypt (можно пропустить): " email

if ! getent ahosts "$domain" >/dev/null; then
  die "домен $domain никуда не указывает. Добавьте в DNS A-запись с IP этого сервера и запустите снова"
fi

# --- .env --------------------------------------------------------------------

env_file=$dir/.env
umask 077
if [ ! -f "$env_file" ]; then
  if [ -f "$dir/.env.example" ]; then cat "$dir/.env.example" >"$env_file"; else : >"$env_file"; fi
fi
chmod 600 "$env_file"

get_env() { sed -n "s/^$1=//p" "$env_file" | tail -n 1; }
# Значение передаётся через окружение, поэтому не видно в списке процессов и может содержать любые символы.
set_env() {
  local tmp; tmp=$(mktemp "$dir/.env.XXXXXX")
  NAME=$1 VALUE=$2 awk '
    index($0, ENVIRON["NAME"] "=") == 1 || index($0, "# " ENVIRON["NAME"] "=") == 1 {
      if (!done) print ENVIRON["NAME"] "=" ENVIRON["VALUE"]
      done = 1; next
    }
    { print }
    END { if (!done) print ENVIRON["NAME"] "=" ENVIRON["VALUE"] }' "$env_file" >"$tmp"
  cat "$tmp" >"$env_file" # не mv: сохраняет владельца файла
  rm -f "$tmp"
}

if [ -z "$(get_env TG_API_ID)" ] || [ -z "$(get_env TG_API_HASH)" ]; then
  say "Ключи Telegram: https://my.telegram.org -> API development tools"
  read -rp "api_id: " api_id
  [[ $api_id =~ ^[0-9]+$ ]] || die "api_id - это число"
  read -rsp "api_hash (не отображается): " api_hash; echo
  [[ $api_hash =~ ^[0-9a-f]{32}$ ]] || die "api_hash - это 32 символа 0-9 и a-f"
  set_env TG_API_ID "$api_id"
  set_env TG_API_HASH "$api_hash"
fi
if [ -z "$(get_env APP_SECRET)" ]; then
  set_env APP_SECRET "$(head -c 32 /dev/urandom | base64 | tr -d '\n')"
  echo "APP_SECRET создан. Сохраните копию $env_file: без неё всем придётся войти заново."
fi
set_env COOKIE_SECURE 1
set_env TRUST_PROXY 1

# --- Порт --------------------------------------------------------------------

dc() { docker compose --project-directory "$dir" -f "$compose" "$@"; }

# Порт, который уже занимает само приложение: при повторном запуске он не считается чужим.
own_port=$(dc port app 8080 2>/dev/null || true); own_port=${own_port##*:}
valid_port() { [[ $1 =~ ^[1-9][0-9]{0,4}$ ]] && [ "$1" -ge 1024 ] && [ "$1" -le 65535 ]; }
port_free() { [ "$1" = "$own_port" ] || ! (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

suggested=$(get_env APP_PORT)
valid_port "$suggested" || suggested=8080
while ! port_free "$suggested"; do
  suggested=$((suggested + 1))
  valid_port "$suggested" || die "не нашёл свободный порт"
done
while :; do
  read -rp "Внутренний порт приложения, 1024-65535 [$suggested]: " port || die "ввод прерван"
  port=${port:-$suggested}
  if ! valid_port "$port"; then echo "Нужно число от 1024 до 65535."
  elif ! port_free "$port"; then echo "Порт $port занят другой программой."
  else break; fi
done
set_env APP_PORT "$port"
umask 022

# --- Приложение --------------------------------------------------------------

say "Собираю и запускаю приложение"
dc up -d --build --wait || { dc logs --tail 30; die "приложение не запустилось, журнал выше"; }

read -rp "Скачать голоса для озвучки, около 1 ГБ? [y/N]: " voices
if [[ $voices =~ ^[YyДд] ]]; then
  dc run --rm --no-deps --entrypoint python app /tools/install_tts.py /data/tts \
    || echo "Голоса не скачались. Остальное работает; чтобы повторить, запустите скрипт ещё раз."
fi

# --- nginx и HTTPS -----------------------------------------------------------

say "Настраиваю nginx"
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -yq nginx certbot python3-certbot-nginx

conf=/etc/nginx/conf.d/tgtweaks.conf
backup=
if [ -f "$conf" ]; then backup=$(mktemp); cp "$conf" "$backup"; fi
listen6=
[ -f /proc/net/if_inet6 ] && listen6="listen [::]:80;"

cat >"$conf" <<NGINX
# Создан init-nginx.sh, при повторном запуске перезаписывается. Строки про SSL добавляет certbot.
map \$http_upgrade \$tgtweaks_connection {
    default upgrade;
    ''      "";
}

server {
    listen 80;
    $listen6
    server_name $domain;

    # Лимит приложения - 300 МБ, проверяет его оно само.
    client_max_body_size 310m;

    location / {
        proxy_pass http://127.0.0.1:$port;
        proxy_http_version 1.1;
        proxy_set_header Host \$http_host;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header Upgrade \$http_upgrade;
        proxy_set_header Connection \$tgtweaks_connection;

        # Файлы идут сразу в приложение; ответ приходит после конвертации, она бывает долгой.
        proxy_request_buffering off;
        proxy_read_timeout 15m;
        proxy_send_timeout 15m;
    }
}
NGINX

if ! nginx -t; then
  if [ -n "$backup" ]; then cp "$backup" "$conf"; else rm -f "$conf"; fi
  die "nginx не принял настройки, прежние возвращены"
fi
systemctl enable --now nginx
systemctl reload nginx

if command -v ufw >/dev/null && ufw status | grep -q '^Status: active'; then
  ufw allow 'Nginx Full'
fi

say "Получаю сертификат"
account=(--register-unsafely-without-email)
[ -n "$email" ] && account=(--email "$email" --no-eff-email)
# --cert-name: отдельный сертификат, чужие на этом сервере certbot не трогает.
certbot --nginx -n --agree-tos "${account[@]}" --redirect --keep-until-expiring --cert-name "$domain" -d "$domain" \
  || die "сертификат не получен, причина выше. Частая: $domain не указывает на этот сервер или закрыты порты 80 и 443"

say "Готово: https://$domain"
echo "Сертификат продлевается сам. Журнал: docker compose -f $compose logs -f"
