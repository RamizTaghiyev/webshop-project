import { formatPrice, type Product } from '../mockData'

// Placeholder thumbnail colour per product type until real preview images exist.
const thumb: Record<string, string> = {
  '3d-model': 'from-sky-300 to-indigo-300',
  audio: 'from-emerald-300 to-teal-300',
  image: 'from-amber-200 to-orange-300',
  archive: 'from-fuchsia-300 to-purple-300',
  document: 'from-neutral-200 to-neutral-400',
}

export default function ProductCard({ product }: { product: Product }) {
  const soldOut = product.stock === 0
  return (
    <article className="group overflow-hidden rounded-2xl bg-neutral-200 text-neutral-900 transition hover:-translate-y-0.5 hover:shadow-lg hover:shadow-black/40">
      <div className={`relative aspect-[16/9] bg-gradient-to-br ${thumb[product.type] ?? thumb.document}`}>
        <span className="absolute top-2 left-2 rounded-md bg-black/60 px-2 py-0.5 text-xs text-white">
          {product.type}
        </span>
        {soldOut && (
          <span className="absolute top-2 right-2 rounded-md bg-red-600 px-2 py-0.5 text-xs text-white">Sold out</span>
        )}
      </div>
      <div className="p-3">
        <h3 className="truncate font-semibold">{product.name}</h3>
        <p className="truncate text-sm text-neutral-600">{product.shortDescription ?? product.category}</p>
        <div className="mt-2 flex items-center justify-between text-sm">
          <span className="font-medium">{formatPrice(product.priceMinor, product.currency)}</span>
          <span className={soldOut ? 'text-red-600' : 'text-neutral-600'}>
            {soldOut ? '0 left' : `${product.stock} left`}
          </span>
        </div>
      </div>
    </article>
  )
}
