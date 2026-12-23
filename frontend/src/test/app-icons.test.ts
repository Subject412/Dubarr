/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const here = dirname(fileURLToPath(import.meta.url))
const PUBLIC_DIR = resolve(here, '../../public')

const PNG_SIGNATURE = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])

const ICONS: Array<{ file: string; size: number }> = [
  { file: 'icon-1024.png', size: 1024 },
  { file: 'icon-512.png', size: 512 },
  { file: 'icon-192.png', size: 192 },
  { file: 'apple-touch-icon.png', size: 180 },
  { file: 'favicon-32.png', size: 32 },
]

describe('static app icons', () => {
  for (const { file, size } of ICONS) {
    it(`${file} is a square ${size}x${size} 8-bit RGBA PNG`, () => {
      const png = readFileSync(resolve(PUBLIC_DIR, file))
      expect(png.length).toBeGreaterThan(33)
      expect(png.subarray(0, 8).equals(PNG_SIGNATURE)).toBe(true)
      expect(png.subarray(12, 16).toString('ascii')).toBe('IHDR')
      const width = png.readUInt32BE(16)
      const height = png.readUInt32BE(20)
      const bitDepth = png[24]
      const colourType = png[25]
      expect(width).toBe(size)
      expect(height).toBe(size)
      expect(width).toBe(height)
      expect(bitDepth).toBe(8)
      expect(colourType).toBe(6)
    })
  }
})
