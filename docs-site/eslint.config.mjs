import stylistic from '@stylistic/eslint-plugin';
import tseslint from 'typescript-eslint';

// The rule sees an export statement as the parent of its declaration.
const functions = [
  'FunctionDeclaration',
  'VariableDeclaration[declarations.0.init.type="ArrowFunctionExpression"]',
  'VariableDeclaration[declarations.0.init.type="FunctionExpression"]',
  'ExportDefaultDeclaration[declaration.type="FunctionDeclaration"]',
  'ExportDefaultDeclaration[declaration.type="ArrowFunctionExpression"]',
  'ExportNamedDeclaration[declaration.type="FunctionDeclaration"]',
  'ExportNamedDeclaration[declaration.declarations.0.init.type="ArrowFunctionExpression"]',
  'ExportNamedDeclaration[declaration.declarations.0.init.type="FunctionExpression"]',
];

export default [
  {
    ignores: [
      '**/node_modules/**',
      '**/vendor/**',
      '**/dist/**',
      '**/build/**',
      '**/.angular/**',
      '**/coverage/**',
      '**/releases/**',
      '**/test-results/**',
      '**/playwright-report/**',
      '**/.results/**',
      '**/generated/**',
      '**/*.generated.*',
      '**/*.min.js',
      '**/*.bundle.js',
    ],
  },
  {
    files: ['**/*.{ts,tsx,js,jsx,mjs,cjs,mts,cts}'],
    languageOptions: { parser: tseslint.parser },
    plugins: { '@stylistic': stylistic },
    rules: {
      '@stylistic/eol-last': ['error', 'always'],
      '@stylistic/no-multiple-empty-lines': ['error', { max: 1, maxEOF: 0 }],
      '@stylistic/lines-between-class-members': [
        'error',
        { enforce: [{ blankLine: 'always', prev: '*', next: 'method' }] },
        { exceptAfterOverload: true },
      ],
      '@stylistic/padding-line-between-statements': [
        'error',
        {
          blankLine: 'always',
          prev: '*',
          next: functions.map((selector) => ({ selector })),
        },
        { blankLine: 'any', prev: 'function-overload', next: 'function' },
      ],
    },
  },
  {
    files: ['**/*.{ts,tsx,mts,cts}'],
    plugins: { '@typescript-eslint': tseslint.plugin },
    rules: {
      '@typescript-eslint/explicit-member-accessibility': ['error', { accessibility: 'explicit' }],
    },
  },
];
