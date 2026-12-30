# aux4 curl oauth begin

## start with private dynamic credentials

```execute
set -eu
umask 077
dir=$(mktemp -d)
trap 'rm -r -- "$dir"' EXIT
echo '{"clientId":"test-client","clientSecret":"private-value"}' > "$dir/client"
aux4 curl oauth begin --credentialsFile "$dir/client" --sessionFile "$dir/session" --authUrl https://example.org/authorize --tokenUrl https://example.org/token --redirectUri https://app.example/callback --params '{"scope":"read"}' > "$dir/output"
grep -q 'code_challenge_method=S256' "$dir/output"
grep -q 'client_id=test-client' "$dir/output"
if grep -q 'private-value' "$dir/output" "$dir/session"; then exit 1; fi
echo 'Private grant started'
```

```expect
Private grant started
```
