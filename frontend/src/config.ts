export const PUBLIC_S3_BASE_URL = (import.meta as any).env?.VITE_PUBLIC_S3_BASE_URL || 'http://localhost:9000'
export const S3_BUCKET = (import.meta as any).env?.VITE_S3_BUCKET || 'ecommerce-assets'

export function buildPublicUrl(objectKey: string): string {
  const base = PUBLIC_S3_BASE_URL.replace(/\/$/, '')
  const key = objectKey.replace(/^\//, '')
  return `${base}/${S3_BUCKET}/${key}`
}
