#### Description

Use `aux4 curl oauth begin` and `aux4 curl oauth complete` when each application has its own client ID and secret. The caller chooses a private credentials file per application. No separate callback server is required for a local grant. The shared commands leave the interactive login untouched.

Store `clientId` and `clientSecret` as strings in a JSON object in `client.json` with mode 0600. Use a trusted, private directory for all three files. Keep secrets out of public parameters and URLs.

```bash
aux4 curl oauth begin --credentialsFile client.json --sessionFile pending.json \
  --authUrl https://provider.example/authorize --tokenUrl https://provider.example/token \
  --redirectUri https://app.example/api/callback --params '{"scope":"read write"}'
```

For a local grant, register `http://localhost:9876/callback` with the provider and use that value for `--redirectUri`. Run `complete` without `--responseFile`. It starts a listener bound to loopback, prints the approval URL, validates the returned state, and exchanges the code. Open the URL on the same computer while the command waits. The browser displays the authentication result after the token exchange. The provider authorization and token endpoints must still use HTTPS.

For a hosted grant, open the returned `url` in the browser. Store the callback's actual `state` and `code` in a private `approval.json` file. When using a shared OAuth session store, retrieve the code by the exact state from the pending request. On denial, provide `error` instead of `code`.

#### Usage

```bash
aux4 curl oauth complete --credentialsFile client.json --sessionFile pending.json \
  --responseFile approval.json --tokenUrl https://provider.example/token
```

The session expires after five minutes. Completion checks the state, client ID and token endpoint, consumes the session and posts the code to the HTTPS endpoint using client credentials in the form body. Redirects are refused. The JSON grant on stdout can contain tokens and provider-specific fields. Keep it private, verify the provider identity before use, and remove the approval file. Start a new session after denial, expiry or an unsuccessful exchange.

PKCE S256 is enabled by default. Use `--pkce false` only for confidential clients whose provider requires a plain authorization code flow. `--params` accepts public string fields, including provider-specific scopes.
