// Фото лота на стороне клиента: правила, список для редактора и загрузка. Чистый модуль (без Vue).
// Те же ограничения проверяет сервер; здесь они нужны, чтобы не гонять заведомо лишнее по сети.

export const MAX_PHOTOS = 5 // совпадает с model.MaxLotImages на сервере
export const MAX_PHOTO_BYTES = 5 * 1024 * 1024
export const PHOTO_TYPES = ['image/jpeg', 'image/png', 'image/gif', 'image/webp']
export const PHOTO_ACCEPT = PHOTO_TYPES.join(',')

let seq = 0
const nextKey = () => 'photo-' + ++seq

// Элемент списка в редакторе: либо уже сохранённое фото ({ url, thumb }), либо выбранный файл ({ file, preview }).
// uploaded — результат загрузки файла на сервер: после неудачного «Сохранить» повторно не грузим.

export function fromImages(images) {
  return (images || []).map((im) => ({ key: nextKey(), url: im.url, thumb: im.thumb || im.url, file: null, preview: '', uploaded: null }))
}

export function fromFile(file) {
  return { key: nextKey(), url: '', thumb: '', file, preview: URL.createObjectURL(file), uploaded: null }
}

// Картинка для показа: миниатюра сохранённого фото или превью выбранного файла
export function shownSrc(item) {
  return item.preview || item.thumb || item.url
}

// Текст ошибки для файла, который нельзя взять; пустая строка — файл подходит
export function checkFile(file) {
  if (!PHOTO_TYPES.includes(file.type)) return 'допустимы JPEG, PNG, GIF и WebP'
  if (file.size > MAX_PHOTO_BYTES) return 'больше 5 МБ'
  if (file.size === 0) return 'пустой файл'
  return ''
}

// Перенос элемента с позиции from на позицию to; исходный список не меняется
export function moveItem(list, from, to) {
  if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) return list
  const next = list.slice()
  const [item] = next.splice(from, 1)
  next.splice(to, 0, item)
  return next
}

// «Сделать главным» — поставить на первое место
export const makeMain = (list, index) => moveItem(list, index, 0)

// Освобождает blob-ссылки превью (у сохранённых фото их нет)
export function releasePreviews(list) {
  for (const item of list) {
    if (item.preview) {
      URL.revokeObjectURL(item.preview)
      item.preview = ''
    }
  }
}

// Набор отличается от сохранённого: добавлены файлы, что-то удалено или поменялся порядок
export function isChanged(list, images) {
  if (list.some((item) => item.file)) return true
  if (list.length !== images.length) return true
  return list.some((item, i) => item.url !== images[i].url)
}

// Загружает новые файлы по одному и возвращает url всех фото в порядке списка.
// upload(file) → { url, thumb }. Уже загруженное повторно не отправляется.
export async function uploadAll(list, upload) {
  const urls = []
  for (const item of list) {
    if (item.file && !item.uploaded) item.uploaded = await upload(item.file)
    urls.push(item.uploaded ? item.uploaded.url : item.url)
  }
  return urls
}
