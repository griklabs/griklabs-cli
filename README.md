# griklabs-cli

Command-line client for GrikLabs.

## Install

On macOS or Linux:

```
curl -fsSL https://raw.githubusercontent.com/griklabs/griklabs-cli/main/install.sh | sh
```

This installs the latest release to `~/.local/bin`. For another version, or a
pre-release, name it:

```
curl -fsSL https://raw.githubusercontent.com/griklabs/griklabs-cli/main/install.sh | sh -s -- v0.1.0-rc.1
```

On Windows, download a zip from the
[releases page](https://github.com/griklabs/griklabs-cli/releases).

## Sign in

```
griklabs login
```

This prints a code and a link, and opens the link in your browser when it can.
Approve the login there. The API key is kept in your system keychain; a second
`griklabs login` replaces it and revokes the old one. `griklabs whoami` shows the
account, and `griklabs logout` revokes the key and deletes it.

In CI, set `GRIKLABS_API_KEY` instead. `login` and `logout` refuse to run while
it is set.

## Verify a download

Release files carry a signed build attestation. With the GitHub CLI:

```
gh attestation verify griklabs_linux_amd64.tar.gz --repo griklabs/griklabs-cli
```

## Run from source

```
go run ./cmd/griklabs help
```
