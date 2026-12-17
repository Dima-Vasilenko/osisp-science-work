import { Route, Routes } from 'react-router-dom'
import Layout from './components/Layout'
import Analytics from './pages/Analytics'
import Dashboard from './pages/Dashboard'
import Events from './pages/Events'
import Experiments from './pages/Experiments'
import ProcessDetails from './pages/ProcessDetails'
import Processes from './pages/Processes'
import Resources from './pages/Resources'
import Settings from './pages/Settings'

export default function App() {
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<Dashboard />} />
        <Route path="processes" element={<Processes />} />
        <Route path="processes/:pid" element={<ProcessDetails />} />
        <Route path="analytics" element={<Analytics />} />
        <Route path="resources" element={<Resources />} />
        <Route path="events" element={<Events />} />
        <Route path="experiments" element={<Experiments />} />
        <Route path="settings" element={<Settings />} />
        <Route path="*" element={<div className="empty">Page not found</div>} />
      </Route>
    </Routes>
  )
}
