import Box from '@mui/material/Box'

/** Shows a code such as ABCD-EFGH-... in groups that are easy to compare. */
export function CodeGroups({ label, code }: { label: string; code: string }) {
  return (
    <Box
      role="group"
      aria-label={label}
      sx={{
        display: 'grid',
        gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
        gap: 1,
        p: { xs: 1.5, sm: 2 },
        borderRadius: 1,
        bgcolor: 'background.default',
      }}
    >
      {code.split('-').map((group, index) => (
        <Box
          key={index}
          component="code"
          sx={{
            textAlign: 'center',
            fontSize: { xs: '1rem', sm: '1.125rem' },
          }}
        >
          {group}
        </Box>
      ))}
    </Box>
  )
}
