export const preview = {
  // Details panel
  details: 'Details',
  description: 'Description',
  type: 'Type',
  size: 'Size',
  modified: 'Modified',
  added: 'Added',
  deleted: 'Deleted',
  location: 'Location',
  damaged:
    'This item could not be decrypted. Its data may be damaged or was encrypted with a key this account does not have. Other items are not affected.',
  unsupported: 'This item was saved by a newer version of Pavilion. Update Pavilion to open it.',

  // Preview
  loading: 'Loading preview',
  failed: 'Preview failed',
  none: 'No preview',
  browserCannotDisplay: 'This browser cannot display the file. Download it to open it.',
  openToLoad: 'Open the file to load a preview.',
  tooLarge: 'This file is too large to preview. Download it to open it.',
  typeNotSupported: 'There is no preview for this type of file.',
  contentOf: 'Content of {name}',
  truncated: 'Only the beginning of this file is shown. Download it to see everything.',

  // PDF
  openingPdf: 'Opening PDF',
  pdfLocked: 'This PDF is protected with a password. Download it to open it.',
  pdfFailed: 'This PDF could not be displayed.',
  page: 'Page {number}',
  firstPageOf: 'Page 1 of {total}',
  pagesOf: 'Pages 1 to {last} of {total}',
  showMorePages: 'Show more pages',
} as const
