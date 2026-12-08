# griklabs-cli

Command-line client for GrikLabs.

```
go run ./cmd/griklabs help
```

## Verify a download

Release files carry a signed build attestation. With the GitHub CLI:

```
gh attestation verify griklabs_linux_amd64.tar.gz --repo griklabs/griklabs-cli
```
