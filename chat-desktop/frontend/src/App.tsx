import { useCallback, useEffect, useMemo, useState } from 'react'
import { Api, findKey, keepKey } from './api'
import ChatScreen from './screens/ChatScreen'
import KeyScreen from './screens/KeyScreen'

export default function App() {
  const [key, setKey] = useState<{ base: string; token: string } | null>(null)
  const [refused, setRefused] = useState(false)
  useEffect(() => {
    void findKey().then(setKey)
  }, [])
  const api = useMemo(() => (key?.token ? new Api(key.base, key.token) : null), [key])
  const denied = useCallback(() => setRefused(true), [])
  if (!key) return null
  if (!api || refused) {
    return (
      <KeyScreen
        refused={refused}
        onKey={(token) => {
          keepKey(token)
          setRefused(false)
          setKey({ ...key, token })
        }}
      />
    )
  }
  return <ChatScreen api={api} onDenied={denied} />
}
