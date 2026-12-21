# How Camus is run

**English** · [Deutsch](GOVERNANCE.de.md)

Who decides about Camus, how, and how somebody comes to decide with them. [CONTRIBUTING.md](CONTRIBUTING.md) says how to
contribute, [SECURITY.md](SECURITY.md) how to report a vulnerability.

## Roles

* **Contributors** are all who open an issue, send a pull request, review one, translate, or answer the questions of
  others. Nobody needs to ask for that.
* **Maintainers** review and merge pull requests, sort the issues, handle the reports of vulnerabilities, make the
  releases, and decide the direction of Camus. They are the members of the team *Maintainers* of the organization
  `camus-cms` on GitHub. Today they are the people of Clouds Sky GmbH who started Camus; Clouds Sky GmbH holds the
  copyright of Camus (see [NOTICE](NOTICE)), each contributor that of their contributions.

## How decisions are made

In the open, in the issues and the pull requests on GitHub; a vulnerability in private until its fix is out (see
[SECURITY.md](SECURITY.md)).

* **A change** is merged once a maintainer who did not write it approved it, and the checks of the CI pass. A
  maintainer's own change waits for the review of another maintainer, as soon as there are two.
* **A larger change** (a new dependency, a change of the protocol of the plugins, of the API, of the format of the
  content or of the configuration, a feature that adds a view or a page type to the core) starts as an issue, and is
  built once a maintainer agreed to the way. Camus is for many kinds of sites: a feature is designed for them, not
  around one.
* **Disagreement** among the maintainers is talked out in the issue. Where they find no consensus, the majority of the
  maintainers decides; with a tie, the maintainers of Clouds Sky GmbH do, as long as Camus is at 0.x.
* **This document, the license, the rules of contributing and the code of conduct** change only by a pull request that
  every maintainer approved. Camus stays under the [Apache License 2.0](LICENSE): what is contributed is licensed under
  it, without a contributor license agreement (see
  [CONTRIBUTING.md](CONTRIBUTING.md#the-developer-certificate-of-origin)).
* **Releases** are made by a maintainer, by a tag of their version; [CHANGELOG.md](CHANGELOG.md) says what each one
  changes.

## Becoming a maintainer

Who has contributed for some months, changes merged, reviews of the work of others, help in the issues, and keeps to the
conventions of Camus, can become a maintainer. A maintainer proposes them to the others; if none of them objects within
two weeks, and the person wants it, they are added to the team.

A maintainer who has not been active for a year becomes an emeritus maintainer and leaves the team, with thanks, and is
welcome back by the same way. A maintainer who breaks the trust of the project (a vulnerability kept secret to
use it, a change merged past the review, treating others badly) is removed by the other maintainers.

## How we treat each other

Stay on the subject, assume the best of others, and criticize the work, not the person.
[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) says what we expect and what we do not accept, how to report a comment that
breaks it, and what the maintainers do then: correct, warn, block for a time or for good, and say why.
