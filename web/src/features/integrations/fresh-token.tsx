import * as React from 'react'

/** A token issued while the page is open, so the connection snippets can carry it. It lives only in memory. */
export interface FreshToken {
  client: string
  token: string
}

const Context = React.createContext<{ fresh?: FreshToken; setFresh: (t: FreshToken | undefined) => void }>({ setFresh: () => {} })

/** FreshTokenProvider keeps the last issued token until the page is left. */
export function FreshTokenProvider({ children }: { children: React.ReactNode }) {
  const [fresh, setFresh] = React.useState<FreshToken>()
  const value = React.useMemo(() => ({ fresh, setFresh }), [fresh])
  return <Context.Provider value={value}>{children}</Context.Provider>
}

export const useFreshToken = () => React.useContext(Context)
