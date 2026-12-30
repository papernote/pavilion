import ArchiveIcon from '@mui/icons-material/FolderZipOutlined'
import AudioIcon from '@mui/icons-material/AudioFileOutlined'
import CodeIcon from '@mui/icons-material/CodeOutlined'
import DocumentIcon from '@mui/icons-material/DescriptionOutlined'
import FileGenericIcon from '@mui/icons-material/InsertDriveFileOutlined'
import FolderIcon from '@mui/icons-material/FolderRounded'
import ImageIcon from '@mui/icons-material/ImageOutlined'
import OpenVaultIcon from '@mui/icons-material/LockOpenRounded'
import LockedVaultIcon from '@mui/icons-material/LockRounded'
import PdfIcon from '@mui/icons-material/PictureAsPdfOutlined'
import PresentationIcon from '@mui/icons-material/SlideshowOutlined'
import SpreadsheetIcon from '@mui/icons-material/TableChartOutlined'
import TextIcon from '@mui/icons-material/ArticleOutlined'
import UnreadableIcon from '@mui/icons-material/ReportGmailerrorredOutlined'
import VideoIcon from '@mui/icons-material/VideoFileOutlined'
import type { SvgIconProps } from '@mui/material/SvgIcon'
import type { ComponentType } from 'react'
import { type FileCategory, fileType } from '@/features/files/fileType'
import type { FileItem } from '@/features/files/item'

const icons: Record<FileCategory, ComponentType<SvgIconProps>> = {
  folder: FolderIcon,
  image: ImageIcon,
  video: VideoIcon,
  audio: AudioIcon,
  pdf: PdfIcon,
  document: DocumentIcon,
  spreadsheet: SpreadsheetIcon,
  presentation: PresentationIcon,
  archive: ArchiveIcon,
  code: CodeIcon,
  text: TextIcon,
  file: FileGenericIcon,
  unreadable: UnreadableIcon,
  'locked-vault': LockedVaultIcon,
  'open-vault': OpenVaultIcon,
}

const colors: Partial<Record<FileCategory, string>> = {
  folder: 'primary.main',
  unreadable: 'error.main',
  'locked-vault': 'primary.main',
  'open-vault': 'primary.main',
}

export function CategoryIcon({ category, size }: { category: FileCategory; size: number }) {
  const Icon = icons[category]
  return <Icon aria-hidden sx={{ fontSize: size, flexShrink: 0, color: colors[category] ?? 'text.secondary' }} />
}

export const FileIcon = ({ item, size }: { item: FileItem; size: number }) => (
  <CategoryIcon category={fileType(item).category} size={size} />
)
