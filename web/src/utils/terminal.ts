let assets: Promise<void> | undefined

function script(path: string) {
  return new Promise<void>((resolve, reject) => {
    const tag = document.createElement('script')
    tag.onload = () => resolve()
    tag.onerror = () => {
      tag.remove()
      reject(new Error(path))
    }
    tag.src = path
    document.head.append(tag)
  })
}

export function loadTerminalAssets() {
  return (assets ??= (async () => {
    if (!document.querySelector('link[href="/xterm.css"]')) {
      const css = document.createElement('link')
      css.rel = 'stylesheet'
      css.href = '/xterm.css'
      await new Promise<void>((resolve, reject) => {
        css.onload = () => resolve()
        css.onerror = () => {
          css.remove()
          reject(new Error(css.href))
        }
        document.head.append(css)
      })
    }
    if (!('Terminal' in window)) await script('/xterm.js')
    if (!('FitAddon' in window)) await script('/addon-fit.js')
  })().catch((e) => {
    assets = undefined
    throw e
  }))
}
