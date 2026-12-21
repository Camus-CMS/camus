# Security

## Reporting a vulnerability

Please report a vulnerability privately through GitHub, not in an issue, a pull request or a discussion:
https://github.com/camus-cms/camus/security/advisories/new (on the repository: *Security*, *Report a vulnerability*).
Only you and the maintainers see the report.

Tell us, as far as you can:

* what is affected: the part of Camus, the version or commit, the configuration it needs;
* how to reproduce it, as short as you can make it;
* what an attacker gains;
* whether and when you intend to publish it.

## What happens then

We confirm the report, and keep you informed in it while we work on a fix. We agree with you on its degree of severity,
as [the threat model](docs/THREATS.md#degrees-of-severity) rates it, which decides how soon the fix comes. The advisory
is published with the release that fixes the vulnerability and names you, unless you would rather not be named. Please
keep it to yourself until then.

## Versions

Camus is at 0.x: fixes go into the newest release and `main` only. Update to the newest release.

## What counts

[The threat model](docs/THREATS.md) says who may do what in Camus and which boundaries Camus holds between them: a
vulnerability is a way past one of them. It counts in Camus as this repository has it: the server (`cmd/camus`), the
plugins in `cmd/`, the themes and extensions, the images and the Helm chart. Not a vulnerability:

* **Development mode** (`authz.dev_user` in the configuration, as in `configs/camus.yaml` and the demo image): every
  request to the editorial server is that user with every role, on purpose. It is for trying Camus on your own machine;
  the server refuses to start in it on an address other machines can reach unless `dev_allow_remote` says so.
* **A vulnerability of a dependency** that Camus does not reach: report it to its project. If Camus is affected and
  needs a fix of its own, report it here as well.
* **Extensions and themes of another catalog**: report them to whoever made them.
