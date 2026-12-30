#### Description

Build a PKCE authorization URL. Keep the verifier private and compare state on return.

#### Usage

```bash
aux4 curl oauth authorize-url --authUrl https://example.org/authorize --clientId app --redirectUri https://app.example/callback --scopes openid,email
```
