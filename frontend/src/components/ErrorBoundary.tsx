import { Component, type ErrorInfo, type ReactNode } from 'react'

interface State {
  error: Error | null
}

export default class ErrorBoundary extends Component<{ children: ReactNode }, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    // Keep the technical details in the console for debugging while showing a
    // friendly, non-blank screen to the user.
    console.error('UI render error:', error, info.componentStack)
  }

  render() {
    if (!this.state.error) return this.props.children
    return (
      <div className="app" style={{ display: 'block' }}>
        <main className="content">
          <div className="page-header">
            <div>
              <h1>Something went wrong</h1>
              <p>The interface hit an unexpected rendering error. The backend keeps running.</p>
            </div>
          </div>
          <div className="notice err">
            <div className="mono small" style={{ whiteSpace: 'pre-wrap', marginBottom: 10 }}>
              {this.state.error.message}
            </div>
            <button className="btn primary" onClick={() => window.location.reload()}>
              Reload
            </button>
          </div>
        </main>
      </div>
    )
  }
}
