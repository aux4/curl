#### Description

POST URL-encoded fields to a fixed URL. The command reads a single JSON object from stdin. Supply a `form` object of string values and an optional `headers` object. Redirects are refused. The default timeout is 45 seconds.

#### Usage

```console
echo '{"form":{"text":"hello & welcome"}}' | aux4 curl form https://example.org/form
```

Use a private pipe for sensitive headers. Credentials passed in this stream stay out of the process argument list.
