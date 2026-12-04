import js from '@eslint/js';
import globals from 'globals';
import pluginVue from 'eslint-plugin-vue';
import tseslint from 'typescript-eslint';

export default [
  {
    ignores: ['dist/**', 'node_modules/**'],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  ...pluginVue.configs['flat/recommended'],
  {
    files: ['scripts/**/*.mjs'],
    languageOptions: {
      globals: {
        ...globals.node,
        ...globals.es2022,
      },
    },
  },
  {
    files: ['**/*.{ts,vue}'],
    languageOptions: {
      globals: {
        ...globals.browser,
        ...globals.es2022,
      },
      parserOptions: {
        parser: tseslint.parser,
        ecmaVersion: 'latest',
        sourceType: 'module',
      },
    },
    rules: {
      'vue/component-api-style': ['error', ['script-setup']],
      '@typescript-eslint/no-explicit-any': 'error',
    },
  },
  {
    files: ['src/contract/**/*.ts'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          paths: [
            { name: 'vue', message: 'contract/ must remain pure TypeScript without Vue.' },
            { name: 'pinia', message: 'contract/ must remain pure TypeScript without Pinia.' },
          ],
          patterns: [
            { group: ['**/api/**', '../api/*'], message: 'contract/ must not import api/.' },
            { group: ['**/stores/**', '../stores/*'], message: 'contract/ must not import stores/.' },
            { group: ['**/components/**', '../components/*'], message: 'contract/ must not import components/.' },
          ],
        },
      ],
    },
  },
  {
    files: ['src/api/**/*.ts'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          paths: [
            { name: 'vue', message: 'api/ transport layer must not import vue.' },
            { name: 'pinia', message: 'api/ transport layer must not import pinia.' },
          ],
          patterns: [
            { group: ['**/stores/**', '../stores/*'], message: 'api/ transport layer must not import stores/.' },
            { group: ['**/components/**', '../components/*'], message: 'api/ transport layer must not import components/.' },
          ],
        },
      ],
    },
  },
  {
    files: ['src/stores/**/*.ts'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            { group: ['**/api/**', '../api/*'], message: 'stores/ must not import api/ directly; use dependency injection via registry.' },
            { group: ['**/components/**', '../components/*'], message: 'stores/ must not import components/.' },
          ],
        },
      ],
    },
  },
  {
    files: ['src/components/ui/**/*.{ts,vue}'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          paths: [
            { name: 'pinia', message: 'components/ui/ primitives must not import pinia.' },
          ],
          patterns: [
            { group: ['**/api/**', '../api/*', '../../api/*'], message: 'components/ui/ primitives must not import api/.' },
            { group: ['**/stores/**', '../stores/*', '../../stores/*'], message: 'components/ui/ primitives must not import stores/.' },
          ],
        },
      ],
    },
  },
  {
    files: ['src/components/{layout,thread,session,file}/**/*.{ts,vue}'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            { group: ['**/api/**', '../api/*', '../../api/*'], message: 'components/ must not import api/ directly; call stores instead.' },
          ],
        },
      ],
      'no-restricted-globals': [
        'error',
        { name: 'fetch', message: 'components/ must not call fetch directly; use stores.' },
        { name: 'EventSource', message: 'components/ must not use EventSource directly; use useEventSync store.' },
      ],
    },
  },
];
