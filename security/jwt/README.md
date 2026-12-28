# JWT authentication

Import `github.com/gblgo/contrib/security/jwt` and run the application with
`gbl run`. A service that only verifies tokens may use a blank import.

```yaml
gbl:
  security:
    jwt:
      enabled: true
      issuer: accounts
      audience: shop
      algorithm: RS256
      public-key: keys/public.pem
      private-key: keys/private.pem
      expiration: 2h
      exclude: [/login]
```

Use matching RSA PEM files of at least 2048 bits. Only the issuer needs
`private-key`. Omit it on other services. Keep keys outside source control.
The issuer and audience are required. The signing lifetime defaults to two
hours. Paths are relative to the working directory or absolute.

After validating the user's credentials in your login handler, issue a token.

```go
token, err := jwt.Sign(userID, map[string]any{"tenant": tenantID})
```

Send the token in a single `Authorization: Bearer <token>` header. The guard
checks the signature, issuer, audience, expiration and nonempty subject.
Missing or invalid credentials receive HTTP 401. Custom claims cannot replace
`sub`, `iss`, `aud`, `iat`, `exp` or `nbf`. Use `jwt.Verify(raw)` to validate a
compact token explicitly.

```go
// @Get("/me")
func me() string {
    return jwt.Subject()
}
```

`jwt.Subject()` and `jwt.Claims()` read the verified identity on the serving
goroutine. They return an empty string and nil outside an authenticated
request. The guard forwards the subject to [Casbin](../casbin/README.md).

Exclusions match exact GBL route templates across all methods. Excluded
routes skip identity binding. If Casbin is also enabled, exclude public
routes in both components. Authentication failures use the GBL logger
without recording tokens or keys.
