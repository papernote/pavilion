import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import { useState } from 'react'
import { SectionCard } from '@/components/common/SectionCard'
import { ResourceList } from '@/features/settings/ResourceList'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { Token, TokensResponse } from '@/services/api/types'
import { CliInstructions } from './CliInstructions'
import { CreateTokenDialog } from './CreateTokenDialog'
import { RevokeTokenDialog } from './RevokeTokenDialog'
import { TokenRow } from './TokenRow'

const loadTokens = (signal: AbortSignal) => api.get<TokensResponse>('/tokens', { signal })

export function TokensSection() {
  const t = useT()
  const { data, error, reload } = useResource(loadTokens)
  const [creating, setCreating] = useState(false)
  const [revoking, setRevoking] = useState<Token | null>(null)

  return (
    <Stack spacing={3}>
      {data?.external_api_enabled === false && (
        <Alert severity="info" variant="outlined">
          {t('tokens.apiDisabled')}
        </Alert>
      )}
      <SectionCard
        title={t('tokens.title')}
        description={t('tokens.help')}
        actions={
          <Button variant="contained" onClick={() => setCreating(true)} disabled={!data}>
            {t('tokens.createToken')}
          </Button>
        }
      >
        <ResourceList items={data?.tokens} error={error} onRetry={reload} emptyText={t('tokens.empty')}>
          {(token) => <TokenRow key={token.id} token={token} onRevoke={() => setRevoking(token)} />}
        </ResourceList>
      </SectionCard>
      <SectionCard title={t('tokens.cliClient')}>
        <CliInstructions />
      </SectionCard>
      {creating && <CreateTokenDialog onClose={() => setCreating(false)} onCreated={reload} />}
      <RevokeTokenDialog token={revoking} path="/tokens" onClose={() => setRevoking(null)} onRevoked={reload} />
    </Stack>
  )
}
