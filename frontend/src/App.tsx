import { useMemo, useState } from 'react'
import Navbar from './components/Navbar'
import ProductCard from './components/ProductCard'
import Sidebar, { type Filters } from './components/Sidebar'
import { products, tags } from './mockData'

export default function App() {
  const [search, setSearch] = useState('')
  const [filters, setFilters] = useState<Filters>({ type: '', category: '', tag: '' })

  const visible = useMemo(() => {
    const q = search.trim().toLowerCase()
    return products.filter(
      (p) =>
        (!filters.type || p.type === filters.type) &&
        (!filters.category || p.category === filters.category) &&
        (!filters.tag || p.tags.includes(filters.tag)) &&
        (!q || p.name.toLowerCase().includes(q) || p.shortDescription?.toLowerCase().includes(q)),
    )
  }, [search, filters])

  return (
    <div className="min-h-screen bg-[#1e1e1e] text-neutral-100">
      <Navbar search={search} onSearch={setSearch} />

      <div className="mx-auto flex max-w-7xl gap-8 px-6 py-6">
        <Sidebar filters={filters} onChange={setFilters} />

        <main className="flex-1">
          <h1 className="mb-4 text-3xl">{filters.category || 'Product Category'}</h1>

          <div className="mb-5 flex flex-wrap items-center gap-2">
            <span className="mr-1 text-neutral-200">Product Tags</span>
            {tags.map((tag) => (
              <button
                key={tag}
                onClick={() => setFilters({ ...filters, tag: filters.tag === tag ? '' : tag })}
                className={
                  filters.tag === tag
                    ? 'rounded-full bg-neutral-100 px-3 py-1 text-sm text-neutral-900'
                    : 'rounded-full bg-white/5 px-3 py-1 text-sm text-neutral-300 ring-1 ring-white/10 hover:bg-white/10'
                }
              >
                {tag}
              </button>
            ))}
          </div>

          {visible.length === 0 ? (
            <p className="py-20 text-center text-neutral-400">No products match these filters.</p>
          ) : (
            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
              {visible.map((p) => (
                <ProductCard key={p.id} product={p} />
              ))}
            </div>
          )}
        </main>
      </div>
    </div>
  )
}
