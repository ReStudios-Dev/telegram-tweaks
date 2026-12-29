import { Bookmark } from 'lucide-react'
import { useEffect, useState } from 'react'

const hues = [28, 75, 150, 195, 250, 300, 345]

export function Avatar({ id, name, image, saved, size = 42 }: { id: string; name: string; image?: Uint8Array; saved?: boolean; size?: number }) {
  const [url, setUrl] = useState<string>()
  useEffect(() => {
    if (!image?.length) return setUrl(undefined)
    const u = URL.createObjectURL(new Blob([image.slice()], { type: 'image/jpeg' }))
    setUrl(u)
    return () => URL.revokeObjectURL(u)
  }, [image])

  const hue = hues[[...id].reduce((a, c) => a + c.charCodeAt(0), 0) % hues.length]
  const initials = name
    .split(/\s+/)
    .map((w) => [...w].find((c) => /[\p{L}\p{N}]/u.test(c)))
    .filter(Boolean)
    .slice(0, 2)
    .join('')
    .toUpperCase()
  return (
    <span className="avatar" aria-hidden style={{ width: size, height: size, fontSize: size * 0.36, ['--h' as string]: hue }}>
      {saved ? <Bookmark size={size * 0.45} /> : url ? <img src={url} alt="" /> : initials}
    </span>
  )
}
