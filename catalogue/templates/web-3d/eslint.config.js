import { defineConfig, globalIgnores } from 'eslint/config';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import tseslint from 'typescript-eslint';

const vendored = [
  'src/client/components/optics/**',
];

export default defineConfig(
  globalIgnores(['dist/**', '.wrangler/**', 'node_modules/**', '.features-gen/**', '.stryker-tmp/**', 'reports/**', 'test-results/**', 'playwright-report/**', 'worker-configuration.d.ts']),
  ...tseslint.configs.recommended,
  {
    files: ['src/client/**/*.{ts,tsx}', 'test/ui/**/*.{ts,tsx}'],
    extends: [reactHooks.configs.flat['recommended-latest']],
    languageOptions: { globals: globals.browser },
  },
  {
    files: vendored,
    rules: {
      'react-hooks/exhaustive-deps': 'off',
      'react-hooks/set-state-in-effect': 'off',
      'react-hooks/refs': 'off',
      'react-hooks/static-components': 'off',
      'react-hooks/purity': 'off',
      'react-hooks/immutability': 'off',
      'react-hooks/incompatible-library': 'off',
      '@typescript-eslint/no-unused-vars': 'off',
    },
  },
  {
    files: [
      'src/client/**/*.{ts,tsx}',
      'src/worker/**/*.{ts,tsx}',
      'src/shared/**/*.{ts,tsx}',
      'test/ui/**/*.{ts,tsx}',
      'test/worker/**/*.{ts,tsx}',
      'e2e/**/*.ts',
    ],
    ignores: vendored,
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      '@typescript-eslint/no-floating-promises': 'error',
      '@typescript-eslint/no-misused-promises': ['error', { checksVoidReturn: { attributes: false } }],
    },
  },
);
