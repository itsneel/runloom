import {
  fromPackageJson,
  withNativeFederation,
} from '@angular-architects/native-federation/config';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const platform = require('@runloom/studio-platform/package.json');

export default withNativeFederation({
  name: 'management',
  exposes: { './Application': './src/app/federation/entry.ts' },
  // Share the installed platform version, not the app's local tarball path.
  shared: fromPackageJson()
    .only([
      '@angular/core',
      '@angular/common',
      '@angular/forms',
      '@angular/platform-browser',
      '@angular/router',
      'rxjs',
      '@runloom/studio-platform',
    ])
    .patch(['@angular/*'], { includeSecondaries: { keepAll: true } })
    .patch(['@runloom/studio-platform'], { requiredVersion: platform.version }),
  skip: ['rxjs/ajax', 'rxjs/fetch', 'rxjs/testing', 'rxjs/webSocket'],
  features: { denseChunking: true, denseExternals: true, strictImports: false },
});
