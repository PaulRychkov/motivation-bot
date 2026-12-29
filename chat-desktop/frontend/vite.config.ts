import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'

const vendor = /[\\/]node_modules[\\/](react|react-dom|scheduler)[\\/]/
const workerParts = ['worker/download.js', 'worker/serve.js']

function assembleShell(): Plugin {
  let root = ''
  let out = ''
  return {
    name: 'assemble-shell',
    apply: 'build',
    configResolved(config) {
      root = config.root
      out = join(config.root, config.build.outDir)
    },
    closeBundle() {
      const source = (file: string) => readFileSync(join(root, file), 'utf8')
      writeFileSync(join(out, 'sw.js'), workerParts.map(source).join('\n'))
      const index = join(out, 'index.html')
      const page = readFileSync(index, 'utf8')
      const named = (pattern: RegExp) => [...page.matchAll(pattern)].map((found) => found[1])
      const [script] = named(/<script type="module" crossorigin src="\.\/([^"]+)"><\/script>/g)
      const [style] = named(/<link rel="stylesheet" crossorigin href="\.\/([^"]+)">/g)
      if (!script || !style) throw new Error('the built page has no entry to hand over')
      const preload = [...named(/<link rel="modulepreload" crossorigin href="\.\/([^"]+)">/g), script]
      const files = readdirSync(join(out, 'assets')).map((name) => [`assets/${name}`, statSync(join(out, 'assets', name)).size])
      const build = JSON.stringify({ script, style, preload, files })
      const bare = page.replace(/\s*<(script type="module"|link rel="stylesheet"|link rel="modulepreload")[^>]*>(<\/script>)?/g, '')
      writeFileSync(
        index,
        bare.replace('</body>', () => `<script id="build" type="application/json">${build}</script>\n<script>\n${source('boot.js')}</script>\n  </body>`),
      )
    },
  }
}

export default defineConfig({
  base: './',
  plugins: [react(), assembleShell()],
  build: {
    rollupOptions: {
      output: { manualChunks: (id) => (vendor.test(id) ? 'react' : undefined) },
    },
  },
})
