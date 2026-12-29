import Box from '@mui/material/Box'
import CircularProgress from '@mui/material/CircularProgress'
import Typography from '@mui/material/Typography'
import { lazy, type ReactNode, Suspense, useState } from 'react'
import { ErrorState } from '@/components/common/StateMessage'
import { FileIcon } from '@/components/files/FileIcon'
import { fileType } from '@/features/files/fileType'
import type { ReadableItem } from '@/features/files/item'
import type { RemoteFile } from '@/features/files/remoteFile'
import type { PreviewSize } from '@/features/preview/loadPreview'
import { usePreview } from '@/features/preview/usePreview'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { radius } from '@/theme/tokens'
import { formatBytes } from '@/utils/formatBytes'

const PdfPreview = lazy(() => import('./PdfPreview'))

const Centered = ({ children }: { children: ReactNode }) => (
  <Box sx={{ display: 'grid', placeItems: 'center', alignContent: 'center', gap: 1.5, minHeight: 200, textAlign: 'center' }}>
    {children}
  </Box>
)

function Loading({ progress = 0 }: { progress?: number }) {
  const t = useT()
  return (
    <Centered>
      <CircularProgress
        size={28}
        aria-label={t('preview.loading')}
        {...(progress > 0 && { variant: 'determinate' as const, value: Math.min(100, progress * 100) })}
      />
    </Centered>
  )
}

export interface PreviewContentProps {
  file: RemoteFile
  item: ReadableItem
  size: PreviewSize
}

function NoPreview({ item, reason }: { item: ReadableItem; reason: string }) {
  return (
    <Centered>
      <FileIcon item={item} size={64} />
      <Typography variant="body2">
        {fileType(item).label}, {formatBytes(item.size ?? 0)}
      </Typography>
      <Typography variant="caption" sx={{ color: 'text.secondary', maxWidth: 320 }}>
        {reason}
      </Typography>
    </Centered>
  )
}

function MediaPreview({ kind, url, name, size }: { kind: 'image' | 'audio' | 'video'; url: string; name: string; size: PreviewSize }) {
  const t = useT()
  const [failed, setFailed] = useState(false)
  const fail = () => setFailed(true)
  if (failed) return <ErrorState title={t('preview.none')} description={t('preview.browserCannotDisplay')} />
  const style = { maxWidth: '100%', maxHeight: size === 'panel' ? 280 : 'calc(100dvh - 128px)', borderRadius: radius.control }
  return (
    <Centered>
      {kind === 'image' && <Box component="img" src={url} alt={name} onError={fail} style={{ ...style, objectFit: 'contain' }} sx={motion.fade} />}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption -- User files come without caption tracks. */}
      {kind === 'video' && <video src={url} aria-label={name} controls playsInline onError={fail} style={style} />}
      {/* eslint-disable-next-line jsx-a11y/media-has-caption -- User files come without caption tracks. */}
      {kind === 'audio' && <audio src={url} aria-label={name} controls onError={fail} style={{ width: '100%', maxWidth: 480 }} />}
    </Centered>
  )
}

export function PreviewContent({ file, item, size }: PreviewContentProps) {
  const t = useT()
  const preview = usePreview(file, size)
  switch (preview.status) {
    case 'loading':
      return <Loading progress={preview.progress} />
    case 'error':
      return <ErrorState title={t('preview.failed')} description={preview.message} onRetry={preview.retry} />
    case 'unsupported': {
      const tooLarge = size === 'panel' ? t('preview.openToLoad') : t('preview.tooLarge')
      return <NoPreview item={item} reason={preview.reason === 'size' ? tooLarge : t('preview.typeNotSupported')} />
    }
    case 'media':
      return <MediaPreview key={preview.url} kind={preview.kind} url={preview.url} name={item.label} size={size} />
    case 'pdf':
      return (
        <Suspense fallback={<Loading />}>
          <PdfPreview blob={preview.blob} {...(size === 'panel' && { maxPages: 1 })} />
        </Suspense>
      )
    case 'text':
      return (
        <>
          <Box
            component="pre"
            // Lets keyboard users scroll long text.
            tabIndex={0}
            aria-label={t('preview.contentOf', { name: item.label })}
            sx={{
              m: 0,
              p: 2,
              lineHeight: 1.5,
              whiteSpace: 'pre-wrap',
              overflowWrap: 'anywhere',
              bgcolor: 'background.default',
              borderRadius: `${radius.control}px`,
              ...(size === 'panel' && { maxHeight: 320, overflowY: 'auto' }),
            }}
          >
            {preview.text}
          </Box>
          {preview.truncated && (
            <Typography variant="caption" component="p" sx={{ color: 'text.secondary', mt: 1 }}>
              {t('preview.truncated')}
            </Typography>
          )}
        </>
      )
  }
}
