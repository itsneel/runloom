import { initFederation } from '@angular-architects/native-federation';

// Resolve this application's shared modules before importing Angular.
initFederation({}, { hostRemoteEntry: { url: '/remoteEntry.json' } })
  .then(() => import('./app/bootstrap'))
  .catch((error) => console.error('Studio bootstrap failed', error));
