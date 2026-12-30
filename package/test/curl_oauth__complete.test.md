# aux4 curl oauth complete

## reject a callback from another request

```execute
set -eu
umask 077
dir=$(mktemp -d)
trap 'rm -r -- "$dir"' EXIT
echo '{"clientId":"test-client","clientSecret":"private-value"}' > "$dir/client"
aux4 curl oauth begin --credentialsFile "$dir/client" --sessionFile "$dir/session" --authUrl https://example.org/authorize --tokenUrl https://example.org/token --redirectUri https://app.example/callback --params '{"scope":"read"}' > "$dir/output"
echo '{"code":"test","state":"unrelated"}' > "$dir/approval"
aux4 curl oauth complete --credentialsFile "$dir/client" --sessionFile "$dir/session" --responseFile "$dir/approval" --tokenUrl https://example.org/token
```

```error:partial
state mismatch
```
