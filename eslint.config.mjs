import html from 'eslint-plugin-html';
import globals from 'globals';

export default [
    {
        files: ['www/**/*.{js,mjs,html}'],
        languageOptions: {ecmaVersion: 2022, sourceType: 'module', globals: globals.browser},
        rules: {
            'no-var': 'error',
            'no-undef': 'error',
            'no-unused-vars': 'warn',
            'prefer-const': 'error',
            quotes: ['error', 'single'],
            semi: 'error',
        },
    },
    {
        files: ['www/**/*.html'],
        plugins: {html},
        languageOptions: {sourceType: 'script'},
    },
    {
        files: ['www/**/*.test.mjs'],
        languageOptions: {ecmaVersion: 2022, globals: globals.node},
    },
];
