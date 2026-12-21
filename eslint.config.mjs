// ESLint for the JavaScript of Camus: the recommended rules and a few that keep the code easy to read. Formatting is
// left to Prettier (.prettierrc.json); eslint-config-prettier switches off every rule that would disagree with it.
import js from '@eslint/js';
import prettier from 'eslint-config-prettier';
import globals from 'globals';

// A name of one letter only where it is used right away (within five lines of its declaration); what lives longer gets
// a name that says what it holds, as varnamelen asks of the Go code. Allowed anywhere: h (builds an element), t
// (translates), C and E (the shared namespaces of the scripts), i, j and k (counters), e (an event or an error) and _.
const SHORT_ALLOWED = new Set(['h', 't', 'C', 'E', 'i', 'j', 'k', 'e', '_']);
const SHORT_DISTANCE = 5;
const shortNames = {
  meta: {
    type: 'suggestion',
    schema: [],
    messages: {
      tooShort: '"{{name}}" is used {{lines}} lines from its declaration: give it a name that says what it holds.',
    },
  },
  create(context) {
    const check = (scope) => {
      for (const variable of scope.variables) {
        if (variable.name.length !== 1 || SHORT_ALLOWED.has(variable.name) || !variable.defs.length) continue;
        const declared = variable.defs[0].name;
        const lines = variable.references.map((ref) => ref.identifier.loc.start.line - declared.loc.start.line);
        const farthest = Math.max(0, ...lines);
        if (farthest > SHORT_DISTANCE)
          context.report({ node: declared, messageId: 'tooShort', data: { name: variable.name, lines: farthest } });
      }
      scope.childScopes.forEach(check);
    };
    return { 'Program:exit': (program) => check(context.sourceCode.getScope(program)) };
  },
};

export default [
  // .claude/ holds the worktrees of Claude Code, each a checkout of its own
  { ignores: ['**/node_modules/', 'content/', 'data/', '.claude/'] },
  js.configs.recommended,
  {
    // The editorial UI, the sign-in pages and the scripts of the themes: plain scripts in the browser, without a build
    // step.
    files: ['**/*.js'],
    languageOptions: { ecmaVersion: 'latest', sourceType: 'script', globals: globals.browser },
    rules: {
      eqeqeq: ['error', 'smart'],
      // "const { theme, ...rest } = value" leaves theme out on purpose
      'no-unused-vars': ['error', { ignoreRestSiblings: true }],
      'no-var': 'error',
      'prefer-const': 'error',
      complexity: ['warn', 20], // the default of ESLint
      'max-depth': ['warn', 4],
      'max-params': ['warn', 4],
      'camus/short-names': 'error',
    },
    plugins: { camus: { rules: { 'short-names': shortNames } } },
  },
  {
    // The tests of the editorial UI run in Node (node --test with jsdom).
    files: ['internal/ui/test/**/*.js'],
    languageOptions: { sourceType: 'commonjs', globals: globals.node },
    // YAML in the expected texts keeps its indentation as it is ("\n  date:"), not as " {2}"
    rules: { 'no-regex-spaces': 'off' },
  },
  {
    // The tools of the repository run in Node: ES modules.
    files: ['tools/**/*.js'],
    languageOptions: { sourceType: 'module', globals: globals.node },
  },
  {
    // Load tests run in k6: ES modules with the globals of k6.
    files: ['deploy/**/*.js'],
    languageOptions: { sourceType: 'module', globals: { __ENV: 'readonly', __VU: 'readonly', __ITER: 'readonly' } },
  },
  prettier,
];
