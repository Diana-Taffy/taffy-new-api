/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import jsQR from 'jsqr'

/**
 * Decoded QR images are scaled down to this longest side before decoding.
 * Larger bitmaps make jsQR slow without improving recognition of a payment code.
 */
const MAX_DECODE_DIMENSION = 1024

/** Reasons a payment-code image could not be decoded. */
export type QrDecodeFailure = 'not-image' | 'unreadable' | 'no-code'

/** Error raised when an uploaded image cannot be turned into payment-code text. */
export class QrDecodeError extends Error {
  readonly reason: QrDecodeFailure

  constructor(reason: QrDecodeFailure) {
    super(reason)
    this.name = 'QrDecodeError'
    this.reason = reason
  }
}

/**
 * Decode the payment-code text embedded in an uploaded QR image.
 *
 * The image never leaves the browser: it is drawn on a canvas, decoded locally
 * and only the resulting text is sent to the server.
 */
export async function decodeQrImageFile(file: File): Promise<string> {
  if (!file.type.startsWith('image/')) {
    throw new QrDecodeError('not-image')
  }
  const objectUrl = URL.createObjectURL(file)
  try {
    const image = await loadImage(objectUrl)
    const scale = Math.min(
      1,
      MAX_DECODE_DIMENSION / Math.max(image.naturalWidth, image.naturalHeight)
    )
    const width = Math.max(1, Math.round(image.naturalWidth * scale))
    const height = Math.max(1, Math.round(image.naturalHeight * scale))
    const canvas = document.createElement('canvas')
    canvas.width = width
    canvas.height = height
    const context = canvas.getContext('2d', { willReadFrequently: true })
    if (!context) {
      throw new QrDecodeError('unreadable')
    }
    context.drawImage(image, 0, 0, width, height)
    const pixels = context.getImageData(0, 0, width, height)
    const decoded = jsQR(pixels.data, width, height, {
      inversionAttempts: 'attemptBoth',
    })
    const text = decoded?.data?.trim() ?? ''
    if (text === '') {
      throw new QrDecodeError('no-code')
    }
    return text
  } finally {
    URL.revokeObjectURL(objectUrl)
  }
}

/** Resolve an <img> element for a local object URL. */
function loadImage(source: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image()
    image.addEventListener('load', () => resolve(image), { once: true })
    image.addEventListener(
      'error',
      () => reject(new QrDecodeError('unreadable')),
      { once: true }
    )
    image.src = source
  })
}
