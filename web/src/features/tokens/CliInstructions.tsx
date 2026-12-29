import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'

export function CliInstructions() {
  const t = useT()
  return (
    <Box>
      <Typography variant="body2" sx={{ fontWeight: 550 }}>
        {t('tokens.cliConnect')}
</Typography>
      <Box component="ol" sx={{ m: 0, mt: 0.5, pl: 2.5, typography: 'body2', color: 'text.secondary', '& li': { mt: 0.5 } }}>
        <li>
          <Trans
            id="tokens.cliRun"
            values={{
              command: (
                <Box component="code" sx={{ color: 'text.primary', overflowWrap: 'anywhere' }}>
                  {`pavilion login ${window.location.origin}`}
                </Box>
              ),
            }}
          />
        </li>
        <li>{t('tokens.cliPassword')}</li>
      </Box>
      <Typography variant="caption" component="p" sx={{ color: 'text.secondary', mt: 1 }}>
        {t('tokens.cliKeepPrivate')}
      </Typography>
    </Box>
  )
}
