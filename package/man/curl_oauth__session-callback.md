#### Description

Receive the JSON query from an aux4/api callback for a grant started by `aux4 oauth begin`. Configure a fixed namespace in the route. The command validates the 64-character hexadecimal state and parks a short-lived code or denial. The response contains a status code, no-store headers and a plain text message. The callback does not exchange the code or change the active login.

#### Usage

```bash
aux4 curl oauth session-callback --namespace example --query "$query"
aux4 curl oauth session-poll --id "example_$state" --dir "${CLOUD_STATE_DIR:-$HOME/.oauth}/example-sessions"
```

Poll with the state from your private pending request. With CLOUD_SYNC_URL and CLOUD_SYNC_TOKEN configured, both commands use the shared store. Pass the matching code and state to `aux4 oauth complete` to finish the grant.
