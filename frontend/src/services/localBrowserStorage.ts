const memoryValues = new Map<string, string>()

const memoryStorage = {
  get length() {
    return memoryValues.size
  },
  clear: () => memoryValues.clear(),
  getItem: (key: string) => memoryValues.get(key) ?? null,
  key: (index: number) => Array.from(memoryValues.keys())[index] ?? null,
  removeItem: (key: string) => memoryValues.delete(key),
  setItem: (key: string, value: string) => {
    memoryValues.set(key, value)
  },
} satisfies Storage

function resilientStorage(primary: Storage, fallback: Storage): Storage {
  return {
    get length() {
      try {
        return primary.length
      } catch {
        return fallback.length
      }
    },
    clear: () => {
      try {
        primary.clear()
      } catch {
        // Ignore and still clear the fallback below.
      }
      fallback.clear()
    },
    getItem: (key: string) => {
      try {
        return primary.getItem(key) ?? fallback.getItem(key)
      } catch {
        return fallback.getItem(key)
      }
    },
    key: (index: number) => {
      try {
        return primary.key(index) ?? fallback.key(index)
      } catch {
        return fallback.key(index)
      }
    },
    removeItem: (key: string) => {
      try {
        primary.removeItem(key)
      } catch {
        // Ignore and still remove the fallback below.
      }
      fallback.removeItem(key)
    },
    setItem: (key: string, value: string) => {
      try {
        primary.setItem(key, value)
        fallback.removeItem(key)
      } catch {
        fallback.setItem(key, value)
      }
    },
  }
}

/** Without local storage the values live in memory only: nothing else may keep a sign-in, least of all window.name, which other sites can read. */
export function browserStorage(): Storage {
  try {
    const storage = window.localStorage
    const key = '__cratedesk_storage_probe__'
    storage.setItem(key, key)
    storage.removeItem(key)
    return resilientStorage(storage, memoryStorage)
  } catch {
    return memoryStorage
  }
}

export function durableBrowserStorage(): Storage {
  try {
    const storage = window.localStorage
    const key = '__cratedesk_durable_storage_probe__'
    storage.setItem(key, key)
    if (storage.getItem(key) !== key) throw new Error('Schreibprüfung fehlgeschlagen.')
    storage.removeItem(key)
    return storage
  } catch (failure) {
    const detail = failure instanceof Error && failure.message ? ` ${failure.message}` : ''
    throw new Error(`Der dauerhafte Browserspeicher ist nicht verfügbar.${detail}`)
  }
}
