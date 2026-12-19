const pollInterval = 5000 // milliseconds

// startPolling loads now and then again every pollInterval after the last load
// has finished. onError returns whether to keep trying. The returned function stops
// it, so an effect can return it: after that, neither callback is called.
export function startPolling<T>(
  load: () => Promise<T>,
  onLoaded: (latest: T) => void,
  onError: (err: unknown) => boolean,
): () => void {
  let stopped = false
  let timer: number | undefined

  async function poll() {
    try {
      const latest = await load()
      if (stopped) return
      onLoaded(latest)
    } catch (err) {
      if (stopped || !onError(err)) return
    }
    timer = setTimeout(poll, pollInterval)
  }

  poll()
  return () => {
    stopped = true
    clearTimeout(timer)
  }
}
