import antfu from '@antfu/eslint-config'

export default antfu(
  {
    vue: true,
    typescript: true,
    formatters: false,
    stylistic: false
  },
  {
    rules: {
      'import/consistent-type-specifier-style': 'off',
      'jsonc/sort-keys': 'off',
      'perfectionist/sort-imports': 'off',
      'perfectionist/sort-named-imports': 'off',
      'prefer-template': 'off',
      'vue/attributes-order': 'off',
      'vue/html-self-closing': 'off',
      'vue/prefer-template': 'off',
      'vue/singleline-html-element-content-newline': 'off'
    }
  }
)
