#### Description

Exchange a code and return a mapped user profile. Pass --includeTokens true only when the caller needs token access.

#### Usage

```bash
aux4 curl oauth exchange --tokenUrl https://example.org/token --userinfoUrl https://example.org/me --clientId app --redirectUri https://app.example/callback --code "$code" --codeVerifier "$verifier"
```
