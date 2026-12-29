import { useState } from 'react'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { SettingRow } from '@/components/common/SectionCard'
import { TouchSwitch } from '@/components/common/TouchSwitch'
import { useRetained } from '@/hooks/useRetained'
import { explained } from '@/utils/explained'

interface Confirmation {
  title: string
  text: string
  label: string
}

interface SettingSwitchProps {
  label: string
  description: string
  checked: boolean
  confirmOn: Confirmation
  confirmOff: Confirmation
  onChange: (checked: boolean) => Promise<void>
}

/** Every change is confirmed, because it affects all users at once. */
export function SettingSwitch({ label, description, checked, confirmOn, confirmOff, onChange }: SettingSwitchProps) {
  const [wanted, setWanted] = useState<boolean | null>(null)
  const { title, text, label: confirmLabel } = useRetained(wanted) ? confirmOn : confirmOff
  return (
    <>
      <SettingRow
        label={label}
        description={description}
        control={<TouchSwitch label={label} checked={checked} onChange={setWanted} />}
      />
      <ConfirmDialog
        open={wanted !== null}
        title={title}
        description={text}
        confirmLabel={confirmLabel}
        onConfirm={async () => {
          if (wanted !== null) await explained(onChange(wanted))
        }}
        onClose={() => setWanted(null)}
      />
    </>
  )
}
