import { initFederation } from '@angular-architects/native-federation';

// Resolve this application's shared modules before importing Angular.
initFederation({}, { hostRemoteEntry: { url: '/remoteEntry.json' } })
  .then(async (runtime) => (await import('./app/bootstrap')).bootstrap(runtime))
  .catch((error) => console.error('Studio bootstrap failed', error));
