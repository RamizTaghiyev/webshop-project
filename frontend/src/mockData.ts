// Mock data shaped like the backend's /api/products response (see backend/main.go).
// Swap for a fetch('/api/products') once the API has real data.

export type Product = {
  id: string
  name: string
  slug: string
  shortDescription: string | null
  priceMinor: number
  currency: string
  type: string // product_types.slug
  category: string
  tags: string[]
  stock: number
}

export const productTypes = [
  { slug: '3d-model', name: '3D Models' },
  { slug: 'audio', name: 'Audio' },
  { slug: 'image', name: 'Images' },
  { slug: 'archive', name: 'Archives' },
  { slug: 'document', name: 'Documents' },
]

export const categories = ['Environments', 'Characters', 'Props', 'Music', 'Sound FX', 'Textures', 'Guides']

export const tags = ['low-poly', 'stylized', 'realistic', 'sci-fi', 'fantasy', 'loopable', 'pbr', 'pixel-art']

const p = (
  n: number,
  name: string,
  type: string,
  category: string,
  tags: string[],
  priceMinor: number,
  stock: number,
  shortDescription: string | null = null,
): Product => ({
  id: `00000000-0000-0000-0000-${String(n).padStart(12, '0')}`,
  name,
  slug: name.toLowerCase().replace(/[^a-z0-9]+/g, '-'),
  shortDescription,
  priceMinor,
  currency: 'USD',
  type,
  category,
  tags,
  stock,
})

export const products: Product[] = [
  p(1, 'Low-poly Tree Pack', '3d-model', 'Environments', ['low-poly', 'stylized'], 1499, 25, '40 trees, 3 LODs each'),
  p(2, 'Ambient Forest Loop', 'audio', 'Music', ['loopable', 'fantasy'], 499, 10, 'Seamless 3-minute loop'),
  p(3, 'Sci-Fi Crate Kit', '3d-model', 'Props', ['sci-fi', 'pbr'], 999, 40),
  p(4, 'Knight Character', '3d-model', 'Characters', ['fantasy', 'realistic'], 2999, 5, 'Rigged and animated'),
  p(5, 'UI Click Sounds', 'audio', 'Sound FX', ['sci-fi'], 299, 100),
  p(6, 'Stone Wall Textures', 'image', 'Textures', ['pbr', 'realistic'], 799, 30, '4K, tileable'),
  p(7, 'Pixel Dungeon Tiles', 'image', 'Environments', ['pixel-art', 'fantasy'], 599, 0),
  p(8, 'Starter Asset Bundle', 'archive', 'Props', ['low-poly', 'stylized'], 4999, 3),
  p(9, 'Lighting Setup Guide', 'document', 'Guides', ['realistic'], 0, 999, 'Free PDF'),
  p(10, 'Spaceship Hangar', '3d-model', 'Environments', ['sci-fi', 'pbr'], 3499, 8),
  p(11, 'Battle Theme', 'audio', 'Music', ['fantasy', 'loopable'], 899, 15),
  p(12, 'Cartoon Animals', '3d-model', 'Characters', ['stylized', 'low-poly'], 1999, 12),
]

export function formatPrice(minor: number, currency: string) {
  if (minor === 0) return 'Free'
  return new Intl.NumberFormat('en-US', { style: 'currency', currency }).format(minor / 100)
}
