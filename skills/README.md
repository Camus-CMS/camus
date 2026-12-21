# Skills for coding agents

Skills that teach a coding agent to work with Camus, in the open format of [Agent Skills](https://agentskills.io): a
folder with a `SKILL.md`, whose description tells the agent when to load it. They are for those who use Camus, in a
project of their own; the rules for changing Camus itself are in [CLAUDE.md](../CLAUDE.md).

| Skill | For |
|---|---|
| [camus-theme](camus-theme/SKILL.md) | writing a theme: the look of a site, its templates, styles and settings |
| [camus-extension](camus-extension/SKILL.md) | writing an extension: page types with their fields, content elements, their views |
| [camus-plugin](camus-plugin/SKILL.md) | writing a plugin: a program that hears events, gives templates functions, answers routes, checks a release, serves AI |
| [camus-move-site](camus-move-site/SKILL.md) | moving a site from WordPress or TYPO3 to Camus, and checking what came over |

The skills link to the documents of Camus on GitHub for the details; [llms.txt](../llms.txt) lists all of them.

## Installing them

**Claude Code:** the repository is a marketplace of plugins with one plugin, `camus`, that brings all four skills:

```
/plugin marketplace add camus-cms/camus
/plugin install camus@camus
```

Claude Code then loads a skill when a task fits its description, or when it is named, as `/camus:camus-theme`.

**Other agents** that read skills (Codex from `.agents/skills/`, GitHub Copilot from `.github/skills/`, and others from
a folder of their own): copy the folders of the skills you want into the folder your agent reads skills from, in your
project or in your home directory, and copy them again when Camus changes.

## Writing a skill

A skill is a task that people who use Camus do more than once, and that an agent gets wrong without it. Its `SKILL.md`
starts with the `name` of its folder and a `description` of what it does and when to use it; its text says the steps and
the rules, and links to the documents rather than copying them. A test of the repository
(`tools/repotest/agents_test.go`) checks the format, that `llms.txt` and the plugin (`.claude-plugin/plugin.json`) name
every skill, and that the marketplace of the repository (`../.claude-plugin/marketplace.json`) offers the plugin.
