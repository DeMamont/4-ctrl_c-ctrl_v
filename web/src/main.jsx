import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { SessionProvider } from './state/session.jsx';
import { Dashboard } from './components/Dashboard.jsx';
import './styles/app.css';

const root = document.getElementById('root');

if (root) {
  createRoot(root).render(
    <StrictMode>
      <SessionProvider>
        <Dashboard />
      </SessionProvider>
    </StrictMode>,
  );
}
