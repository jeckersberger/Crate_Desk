import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import { createHash } from 'node:crypto'
import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { translateSource } from './config/i18n-source.mjs'

/** Ersetzt die Texte, für die es eine Übersetzung gibt; im Quellcode bleibt deutscher Text stehen. */
function translations(): Plugin {
  const pages = `${resolve('src').replace(/\\/g, '/')}/`, folder = resolve('src/i18n/catalog')
  const known = new Set(readdirSync(folder).flatMap(name => Object.keys(JSON.parse(readFileSync(resolve(folder, name), 'utf8')))))
  return {
    name: 'cratedesk-translations',
    enforce: 'pre',
    transform(source, id) {
      if (!id.startsWith(pages) || id.startsWith(`${pages}i18n/`) || !/\.tsx?$/.test(id)) return null
      const { code, keys } = translateSource(source, id, (key: string) => known.has(key))
      return keys.length ? { code, map: null } : null
    },
  }
}

export default defineConfig({
  plugins: [translations(), react(), {
    name: 'cratedesk-production-shell',
    apply: 'build',
    writeBundle(options, bundle) {
      const directory = resolve(options.dir || 'dist')
      // Die PDF-Vorschau braucht ohnehin den Server und wäre offline nur Ballast.
      const files = Array.from(new Set(['/index.html', '/favicon.svg', '/manifest.json', '/icons/icon-192.png', '/icons/icon-512.png',
        ...Object.keys(bundle).filter(name => name.startsWith('assets/') && !/^assets\/pdf(Pages|\.worker)/.test(name) && /\.(js|css|woff2?|svg|png|webp)$/.test(name)).map(name => `/${name}`),
      ])).sort()
      const template = readFileSync(resolve(directory, 'sw.js'), 'utf8')
      const hash = createHash('sha256').update(template)
      for (const name of files) hash.update(name).update(readFileSync(resolve(directory, name.slice(1))))
      const source = template.replace('__CRATEDESK_BUILD__', hash.digest('hex')).replace('[]; // __CRATEDESK_ASSETS__', `${JSON.stringify(files)};`)
      writeFileSync(resolve(directory, 'sw.js'), source)
    },
  }],
  resolve: {
    alias: {
      '@': '/src',
    },
  },
  // Gleichzeitig laufende Testserver dürfen sich ihre vorbereiteten Pakete nicht gegenseitig überschreiben.
  cacheDir: process.env.VITE_CACHE_DIR || 'node_modules/.vite',
  // Nur auf einzelnen Seiten genutzte Pakete gleich beim Start vorbereiten. Sonst baut der
  // Entwicklungsserver beim ersten Aufruf um, und die offene Seite sieht zwei React-Fassungen.
  optimizeDeps: { include: ['recharts', 'pdfjs-dist/legacy/build/pdf.mjs'] },
  server: {
    port: 3000,
    strictPort: false,
    proxy: {
      // Ein Ziel fuer alle Dienste: das Gateway kennt die Routen (docker-compose.yml),
      // damit Entwicklung und Betrieb nicht auseinanderlaufen.
      '/api': {
        target: process.env.CRATEDESK_API_URL || 'http://localhost',
        changeOrigin: true,
        ws: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ['react', 'react-dom', 'react-router-dom'],
          query: ['@tanstack/react-query'],
          ui: ['lucide-react'],
        },
      },
    },
  },
})
