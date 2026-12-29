interface NodeFiles {
  readFileSync(path: string, encoding: 'utf8'): string
  writeFileSync(path: string, data: string): void
}

// A variable specifier, because the application's type check has no Node.js types.
const specifier: string = 'node:fs'

export const nodeFiles = (await import(specifier)) as NodeFiles
