#!/usr/bin/env bash
# Устанавливает frolov-crm. Запускается НА СЕРВЕРЕ скриптом deploy.sh,
# который заранее кладёт рядом бинарник и systemd-юнит.
#
# Ожидает переменные: APP_DIR, ENV_FILE, HTTP_PORT, DOMAIN, ACME_EMAIL.
set -euo pipefail

APP_DIR="${APP_DIR:-/opt/frolov-crm}"
ENV_FILE="${ENV_FILE:-/etc/frolov-crm.env}"
HTTP_PORT="${HTTP_PORT:-80}"
DOMAIN="${DOMAIN:-}"
ACME_EMAIL="${ACME_EMAIL:-}"
HERE="$(cd "$(dirname "$0")" && pwd)"

id -u frolov >/dev/null 2>&1 || useradd --system --home "$APP_DIR" --shell /usr/sbin/nologin frolov
mkdir -p "$APP_DIR/data"

# Файл окружения создаём один раз, чтобы не перетереть секрет и пароль.
if [[ ! -f "$ENV_FILE" ]]; then
  JWT_SECRET="$(head -c 32 /dev/urandom | base64 | tr -d '\n')"
  ADMIN_PASSWORD="$(head -c 12 /dev/urandom | base64 | tr -d '/+=\n' | cut -c1-14)"
  cat > "$ENV_FILE" <<ENV
FROLOV_ENV=prod
FROLOV_ADDR=:${HTTP_PORT}
FROLOV_DB=${APP_DIR}/data/frolov.db
FROLOV_JWT_SECRET=${JWT_SECRET}
FROLOV_ADMIN_LOGIN=admin
FROLOV_ADMIN_PASSWORD=${ADMIN_PASSWORD}
FROLOV_CORS_ORIGINS=*
FROLOV_TOKEN_TTL=87600h
ENV
  chmod 600 "$ENV_FILE"
  echo
  echo "!!! Создан ${ENV_FILE}"
  echo "!!! Логин: admin   Пароль: ${ADMIN_PASSWORD}"
  echo "!!! Запишите пароль — он больше нигде не выводится."
  echo "!!! Если сейчас перенесёте базу со старого сервера, войти нужно будет"
  echo "!!! старым паролем: он хранится в базе, а не в этом файле."
  echo
fi

# Домен дописываем отдельно: он может появиться или смениться позже.
sed -i '/^FROLOV_DOMAIN=/d;/^FROLOV_ACME_EMAIL=/d' "$ENV_FILE"
if [[ -n "$DOMAIN" ]]; then
  echo "FROLOV_DOMAIN=${DOMAIN}" >> "$ENV_FILE"
  [[ -n "$ACME_EMAIL" ]] && echo "FROLOV_ACME_EMAIL=${ACME_EMAIL}" >> "$ENV_FILE"
  echo "==> HTTPS включён для ${DOMAIN}"
fi

# Бот MAX и ИИ: переданное значение заменяет прежнее, пустое не трогает,
# off — убирает строку.
set_env() {
  local key="$1" value="$2"
  [[ -z "$value" ]] && return 0
  sed -i "/^${key}=/d" "$ENV_FILE"
  [[ "$value" == "off" ]] || echo "${key}=${value}" >> "$ENV_FILE"
}
set_env FROLOV_MAX_TOKEN "${MAX_TOKEN:-}"
set_env FROLOV_AI_URL "${AI_URL:-}"
set_env FROLOV_AI_KEY "${AI_KEY:-}"
set_env FROLOV_AI_MODEL "${AI_MODEL:-}"
set_env FROLOV_AI_PROVIDER "${AI_PROVIDER:-}"
set_env FROLOV_ZAI_KEY "${ZAI_KEY:-}"
grep -q '^FROLOV_MAX_TOKEN=' "$ENV_FILE" && echo "==> Бот MAX включён" || true
grep -q '^FROLOV_AI_URL=' "$ENV_FILE" && echo "==> ИИ для бота подключён" || echo "==> ИИ не подключён: бот работает кнопками"

# Печать документов в PDF для отправки клиенту в MAX: официальная сборка
# chrome-headless-shell от Google. Из пакетов Ubuntu Chromium ставится только
# snap-ом, а snap под изолированной службой не запускается. Версия закреплена:
# обновление браузера — осознанный шаг, а не сюрприз при развёртывании.
# Шрифты Liberation метрически совпадают с Times New Roman и Arial — вёрстка
# документа в PDF не поплывёт.
CHROME_VERSION="154.0.8037.57"
CHROME_DIR="$APP_DIR/chrome"
if [[ "$(cat "$CHROME_DIR/VERSION" 2>/dev/null)" != "$CHROME_VERSION" ]]; then
  echo "==> Печать в PDF: ставлю chrome-headless-shell ${CHROME_VERSION}"
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq \
    libatk1.0-0t64 libatk-bridge2.0-0t64 libxcomposite1 libxdamage1 libxfixes3 \
    libxrandr2 libgbm1 libasound2t64 libatspi2.0-0t64 libnss3 \
    fonts-liberation fonts-dejavu-core >/dev/null
  TMP_ZIP="$(mktemp --suffix=.zip)"
  curl -fsSL -o "$TMP_ZIP" \
    "https://storage.googleapis.com/chrome-for-testing-public/${CHROME_VERSION}/linux64/chrome-headless-shell-linux64.zip"
  rm -rf "$CHROME_DIR" "$CHROME_DIR.new"
  # unzip на сервере нет; zipfile распаковывает без прав — возвращаем их сами.
  python3 - "$TMP_ZIP" "$CHROME_DIR.new" <<'PY'
import os, sys, zipfile
z = zipfile.ZipFile(sys.argv[1])
for info in z.infolist():
    path = z.extract(info, sys.argv[2])
    mode = info.external_attr >> 16
    if mode:
        os.chmod(path, mode & 0o777)
PY
  mv "$CHROME_DIR.new/chrome-headless-shell-linux64" "$CHROME_DIR"
  rm -rf "$CHROME_DIR.new" "$TMP_ZIP"
  chmod +x "$CHROME_DIR/chrome-headless-shell"
  echo "$CHROME_VERSION" > "$CHROME_DIR/VERSION"
fi

systemctl stop frolov-crm 2>/dev/null || true
install -m 0755 -o frolov -g frolov "$HERE/frolov-crm" "$APP_DIR/frolov-crm"
install -m 0644 "$HERE/frolov-crm.service" /etc/systemd/system/frolov-crm.service
chown -R frolov:frolov "$APP_DIR"

# Резервное копирование: скрипт рядом с бинарником, каталог копий —
# в /var/backups, отдельно от данных, чтобы не попасть в собственный архив.
install -m 0755 -o frolov -g frolov "$HERE/backup.sh" "$APP_DIR/backup.sh"
install -m 0644 "$HERE/frolov-crm-backup.service" /etc/systemd/system/frolov-crm-backup.service
install -m 0644 "$HERE/frolov-crm-backup.timer" /etc/systemd/system/frolov-crm-backup.timer
install -d -m 0750 -o frolov -g frolov /var/backups/frolov-crm

systemctl daemon-reload
systemctl enable --now frolov-crm
systemctl enable --now frolov-crm-backup.timer
echo "==> Копии базы: ежедневно в 03:30, хранение 14 дней, /var/backups/frolov-crm"

# Файрвол: SSH обязательно первым, иначе можно потерять доступ к серверу.
if command -v ufw >/dev/null 2>&1; then
  ufw allow 22/tcp >/dev/null
  ufw allow 80/tcp >/dev/null
  [[ -n "$DOMAIN" ]] && ufw allow 443/tcp >/dev/null
  ufw --force enable >/dev/null
  echo "==> Файрвол: открыты 22, 80${DOMAIN:+ и 443}"
fi

rm -rf "$HERE"

sleep 3
systemctl --no-pager --lines=20 status frolov-crm || true
