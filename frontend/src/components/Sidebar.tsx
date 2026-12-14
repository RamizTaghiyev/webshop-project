import { categories, productTypes, tags } from '../mockData'
import { ChevronDownIcon } from './Icons'

export type Filters = {
  type: string
  category: string
  tag: string
}

type Props = {
  filters: Filters
  onChange: (filters: Filters) => void
}

export default function Sidebar({ filters, onChange }: Props) {
  return (
    <aside className="w-60 shrink-0 self-start rounded-2xl bg-[#252525] p-5">
      <h2 className="mb-5 text-2xl text-neutral-100">Filters</h2>

      <Select
        label="Product Type"
        value={filters.type}
        options={productTypes.map((t) => ({ value: t.slug, label: t.name }))}
        onChange={(type) => onChange({ ...filters, type })}
      />
      <Select
        label="Product Category"
        value={filters.category}
        options={categories.map((c) => ({ value: c, label: c }))}
        onChange={(category) => onChange({ ...filters, category })}
      />
      <Select
        label="Product Tags"
        value={filters.tag}
        options={tags.map((t) => ({ value: t, label: t }))}
        onChange={(tag) => onChange({ ...filters, tag })}
      />

      <button
        onClick={() => onChange({ type: '', category: '', tag: '' })}
        className="mt-2 text-sm text-neutral-400 hover:text-neutral-100"
      >
        Clear filters
      </button>
    </aside>
  )
}

type SelectProps = {
  label: string
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
}

function Select({ label, value, options, onChange }: SelectProps) {
  return (
    <label className="mb-6 block">
      <span className="mb-2 block text-neutral-200">{label}</span>
      <span className="relative block">
        <select
          value={value}
          onChange={(e) => onChange(e.target.value)}
          className="w-full appearance-none rounded-lg bg-[#1e1e1e] px-3 py-2 pr-8 text-neutral-200 ring-1 ring-white/10 outline-none focus:ring-white/40"
        >
          <option value="">All</option>
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
        <ChevronDownIcon className="pointer-events-none absolute top-1/2 right-2.5 h-4 w-4 -translate-y-1/2 text-neutral-400" />
      </span>
    </label>
  )
}
