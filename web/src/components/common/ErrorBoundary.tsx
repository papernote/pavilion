import { Component, type ReactNode } from 'react'
import { t } from '@/i18n'
import { ErrorState } from './StateMessage'

interface ErrorBoundaryProps {
  children: ReactNode
}

export class ErrorBoundary extends Component<ErrorBoundaryProps, { failed: boolean }> {
  override state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  reset = () => this.setState({ failed: false })

  override render() {
    if (!this.state.failed) return this.props.children
    return <ErrorState description={t('errors.displayFailed')} onRetry={this.reset} />
  }
}
