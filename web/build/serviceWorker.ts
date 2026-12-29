import { createHash } from 'node:crypto'
import { readdir, readFile, writeFile } from 'node:fs/promises'
import { join, relative, sep } from 'node:path'
import { type Plugin, transformWithOxc } from 'vite'

export interface BuildFiles {
  version: string
  precache: Record<string, string>
  onDemand: Record<string, string>
}

const SOURCE = join(import.meta.dirname, '../src/sw/sw.ts')

// The PDF viewer is more than half of the application, and most users rarely need it.
const ON_DEMAND = [/pdfjs-dist\//, /\/PdfPreview\.tsx$/]

export async function compileServiceWorker(files: BuildFiles): Promise<string> {
  const { code } = await transformWithOxc(await readFile(SOURCE, 'utf8'), SOURCE, { sourcemap: false })
  return `const BUILD = ${JSON.stringify(files)};\n${code}`
}

async function listFiles(directory: string): Promise<string[]> {
  const entries = await readdir(directory, { recursive: true, withFileTypes: true })
  return entries
    .filter((entry) => entry.isFile() && !entry.name.startsWith('.') && entry.name !== 'sw.js')
    .map((entry) => relative(directory, join(entry.parentPath, entry.name)).split(sep).join('/'))
    .sort()
}

/** Writes sw.js with the exact list of files in this build. */
export function serviceWorker(): Plugin {
  return {
    name: 'pavilion-service-worker',
    apply: 'build',
    enforce: 'post',
    async writeBundle({ dir }, bundle) {
      if (!dir) throw new Error('The build has no output directory')
      const files: BuildFiles = { version: '', precache: {}, onDemand: {} }
      const version = createHash('sha256')
      for (const name of await listFiles(dir)) {
        const content = await readFile(join(dir, name))
        const hash = createHash('sha256').update(content).digest('base64')
        const output = bundle[name]
        const sources =
          output?.type === 'chunk' ? [output.facadeModuleId ?? ''] : (output?.originalFileNames ?? [])
        const isOnDemand = sources.some((source) => ON_DEMAND.some((pattern) => pattern.test(source)))
        files[isOnDemand ? 'onDemand' : 'precache'][`/${name}`] = `sha256-${hash}`
        version.update(`${name}\n${hash}\n`)
      }
      files.version = version.digest('hex').slice(0, 16)
      await writeFile(join(dir, 'sw.js'), await compileServiceWorker(files))
    },
  }
}
