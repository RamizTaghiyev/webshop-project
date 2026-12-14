import { AccountIcon, BellIcon, SearchIcon } from './Icons'

const links = ['Discover', 'My Library', 'Publish', 'Community', 'News', 'About']

type Props = {
  search: string
  onSearch: (value: string) => void
}

export default function Navbar({ search, onSearch }: Props) {
  return (
    <header className="sticky top-0 z-10 flex items-center gap-4 border-b border-white/5 bg-[#252525] px-6 py-3">
      <div className="rounded-xl bg-neutral-200 px-4 py-2 text-lg font-medium text-neutral-900">Logo</div>

      <nav className="flex items-center gap-1">
        {links.map((link) => (
          <a
            key={link}
            href="#"
            className={
              link === 'Discover'
                ? 'rounded-lg bg-white/10 px-4 py-2 text-neutral-100'
                : 'rounded-lg px-3 py-2 text-neutral-300 hover:bg-white/5 hover:text-neutral-100'
            }
          >
            {link}
          </a>
        ))}
      </nav>

      <label className="mx-2 flex flex-1 items-center gap-2 rounded-full bg-[#1e1e1e] px-4 py-2 text-neutral-400 ring-1 ring-white/10 focus-within:ring-white/40">
        <SearchIcon />
        <input
          value={search}
          onChange={(e) => onSearch(e.target.value)}
          placeholder="Search something..."
          className="w-full bg-transparent text-neutral-100 placeholder-neutral-500 outline-none"
        />
      </label>

      <button className="rounded-full bg-white/5 p-2 text-neutral-300 hover:bg-white/10" aria-label="Notifications">
        <BellIcon />
      </button>
      <button className="rounded-full bg-white/5 p-1.5 text-neutral-300 hover:bg-white/10" aria-label="Account">
        <AccountIcon />
      </button>
    </header>
  )
}
