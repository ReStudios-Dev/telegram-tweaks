import { ApiError } from './socket'

const texts: Record<string, string> = {
  OFFLINE: 'Нет связи с сервером. Повторите, когда соединение вернётся.',
  TELEGRAM_TIMEOUT: 'Telegram не ответил вовремя. Попробуйте ещё раз.',
  BAD_PHONE: 'Проверьте номер: он нужен целиком, с кодом страны.',
  BAD_CODE: 'Код не подошёл. Проверьте цифры и введите ещё раз.',
  CODE_EXPIRED: 'Код устарел. Запросите новый.',
  BAD_PASSWORD: 'Неверный пароль. Попробуйте ещё раз.',
  LOGIN_TIMEOUT: 'Время на вход вышло. Начните заново.',
  TOO_MANY_ATTEMPTS: 'Слишком много попыток. Telegram временно ограничил вход.',
  NOT_REGISTERED: 'На этот номер нет аккаунта Telegram.',
  ACCOUNT_BANNED: 'Telegram заблокировал этот аккаунт.',
  USE_OFFICIAL_APP: 'Telegram просит дополнительную проверку. Войдите сначала в официальном приложении.',
  BAD_API_ID: 'Сервер настроен с неверными TG_API_ID и TG_API_HASH.',
  CHAT_FORBIDDEN: 'В этот чат нельзя писать.',
  CHAT_UNAVAILABLE: 'Чат недоступен. Обновите список чатов.',
  ALREADY_LIVE: 'В этом чате метка уже в эфире.',
  SHARE_ENDED: 'Эта метка уже завершена.',
  TOO_MANY_TARGETS: 'Можно выбрать не больше 20 чатов за раз.',
  MEDIA_FORBIDDEN: 'Здесь запрещены голосовые и кружки.',
  MEDIA_EXPIRED: 'Файл уже удалён с сервера. Выберите его ещё раз.',
  BAD_MEDIA: 'Не получилось прочитать файл. Нужен звук или видео.',
  FILE_TOO_BIG: 'Файл больше 300 МБ. Выберите поменьше.',
  CONVERT_TIMEOUT: 'Файл обрабатывается слишком долго. Попробуйте короче.',
  NO_FFMPEG: 'На сервере не установлен ffmpeg, без него файл не подготовить.',
  TEXT_TOO_LONG: 'Текст длиннее 2000 символов. Сократите его или разбейте на части.',
  NO_TEXT: 'Здесь нечего прочитать: нужны слова или цифры.',
  NO_VOICE: 'Этот голос не установлен. Выберите другой.',
  MEMBERS_HIDDEN: 'В этой группе список участников видят только администраторы.',
  NOT_A_GROUP: 'Дни рождения можно искать в контактах и группах.',
  UNAUTHORIZED: 'Сессия Telegram завершена. Войдите снова.',
}

export function errorText(e: { code: string; retryAfter?: number; retryAfterSec?: number } | unknown): string {
  const { code, retryAfter, retryAfterSec } = e as { code?: string; retryAfter?: number; retryAfterSec?: number }
  if (code === 'FLOOD_WAIT') {
    const s = retryAfter || retryAfterSec || 0
    return `Слишком часто. Попробуйте через ${s < 90 ? `${s} с` : `${Math.ceil(s / 60)} мин`}.`
  }
  if (!(e instanceof ApiError) && !code) console.error(e)
  return texts[code ?? ''] ?? 'Что-то пошло не так. Попробуйте ещё раз.'
}
