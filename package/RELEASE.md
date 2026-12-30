# aux4/curl 1.4.2

Add form requests, dynamic OAuth clients, local callback pages and hosted OAuth sessions with conditional consumption on quota-enabled Cloud VMs.

# aux4/curl 1.3.2

## Security

- Rebuild releases with the pinned Go 1.26.11 toolchain so shipped binaries
  include the current Go standard-library security fixes.

## Added

- **`--brokerToken` for broker login.** `curl oauth login --broker <url>` now
  attaches `Authorization: Bearer <brokerToken>` to the broker's authorize-url,
  session-poll and exchange calls when a token is supplied, so a secured broker
  can authenticate the caller. curl is pure mechanism here: it does not decide
  where the token comes from — the calling package supplies it (e.g. an aux4
  identity token for an aux4 broker). An empty `--brokerToken` sends no header.

## Changed

- A `401`/`403` from the broker's authorize-url now yields a clear message
  ("requires authentication … no valid broker token was supplied. Pass
  --brokerToken …") instead of a generic HTTP error.
