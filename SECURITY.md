# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately through [GitHub's reporting form](https://github.com/Zerout/logpasta/security/advisories/new), not in a public issue or pull request. That way, a fix can be released before attackers learn about the problem.

Please describe:

- What an attacker could do.
- The steps to reproduce the problem.
- The LogPasta version, and how you run it: with Docker or the release binary, and with or without a reverse proxy.

Please give us time to release a fix before you publish any details.

## Supported versions

Only the [latest release](https://github.com/Zerout/logpasta/releases/latest) gets security fixes. The [changelog](CHANGELOG.md) lists them.

## Intended behavior

These aren't vulnerabilities. The README explains [how to secure your deployment](README.md#securing-your-deployment).

- LogPasta has no logins. Anyone who can reach it can upload pastes.
- Anyone who knows a paste's link can read the paste.
- Scripts on other websites can upload pastes. They can't read existing ones.
