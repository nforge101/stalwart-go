# Stalwart API validation

This document records what has been verified against a real Stalwart server, and what is only taken from Stalwart's documentation. If an operation is not listed as verified, the SDK does not claim it works.

Evidence is sanitized. It never contains hostnames, account or domain identifiers, domain names, or credentials.

## Target

| Item | Value |
|------|-------|
| Stalwart image | `stalwartlabs/stalwart:v1.0.1` |
| Image digest | `sha256:b9da4df8b4efc06bc926dd6e990bdeb0ad7b9261a7c3893d74b0461a00bb389b` |
| Validated on | 2026-11-26 |
| Method | `integration_test.go` (build tag `integration`), run against a dedicated local test server |
| Authentication | API key as a bearer token, permission mode `Replace` |
| TLS | Verified by the SDK's default HTTP client against the operating system trust store (locally issued CA) |

## Summary

| Operation | Status |
|-----------|--------|
| `GET /jmap/session` with a bearer API key | Verified |
| `x:Domain/get` (read-only) | Verified |
| Unissued API key is rejected with HTTP 401 | Verified |
| Signed-in key without `sysDomainGet` is denied with a method-level `forbidden` error | Verified; SDK reports `*MethodError` (M3-S1) |
| Key without the sign-in permission is rejected with HTTP 403 | Observed during setup; not covered by an automated test |
| Basic authentication | Not validated |
| `x:Domain/query`, aliases | Not validated (later milestones) |
| `x:Account/get` (read-only) | Verified (M4-S1) |
| `x:Mailbox/get` | Unknown method on v1.0.1 (M4-S1). This is the wrong name: standard JMAP Mail uses `Mailbox/get` (RFC 8621), not yet probed; see M4-S5 |
| `Accounts().List`, `Accounts().Get` (exported reads) | Verified (M4-S2) |

## Verified details

### Authentication and permissions

A bearer API key is accepted on both `/jmap/session` and `/jmap/`. The minimum permissions for reading domains are:

| WebUI label | Internal name |
|-------------|---------------|
| Sign in to the server | `authenticate` |
| Domains Management: Get domains | `sysDomainGet` |

The key's permission mode is `Replace`. A key can narrow its owner's permissions but never extend them.

### Session

```text
GET /jmap/session
Authorization: Bearer API_<redacted>
Accept: application/json
```

The response is HTTP 200 with a JSON object. Its fields are `accounts`, `apiUrl`, `capabilities`, `downloadUrl`, `eventSourceUrl`, `primaryAccounts`, `state`, `uploadUrl`, and `username`. The path of `apiUrl` is `/jmap/`.

Capabilities advertised to the least-privilege key (`authenticate` and `sysDomainGet` only):

```text
urn:ietf:params:jmap:blob
urn:ietf:params:jmap:calendars
urn:ietf:params:jmap:calendars:parse
urn:ietf:params:jmap:contacts
urn:ietf:params:jmap:contacts:parse
urn:ietf:params:jmap:core
urn:ietf:params:jmap:emailpush
urn:ietf:params:jmap:filenode
urn:ietf:params:jmap:mail
urn:ietf:params:jmap:principals
urn:ietf:params:jmap:principals:availability
urn:ietf:params:jmap:quota
urn:ietf:params:jmap:sieve
urn:ietf:params:jmap:submission
urn:ietf:params:jmap:vacationresponse
urn:ietf:params:jmap:webpush-vapid
urn:ietf:params:jmap:websocket
```

Two observations follow from this list:

- `urn:stalwart:jmap` is **not** advertised, yet a request that lists it in `using` succeeds. The SDK must not gate management calls on finding that capability in the session.
- The capability set depends on the key's permissions. A key holding every permission also saw `urn:ietf:params:jmap:metadata`, which the restricted key did not.

### `x:Domain/get`

```text
POST /jmap/
Authorization: Bearer API_<redacted>
Content-Type: application/json
Accept: application/json

{
  "using": ["urn:ietf:params:jmap:core", "urn:stalwart:jmap"],
  "methodCalls": [
    ["x:Domain/get", {"ids": null, "properties": ["name"]}, "c1"]
  ]
}
```

The response is HTTP 200 with a `methodResponses` array containing one entry, `["x:Domain/get", <arguments>, "c1"]`.

| Observation | Result |
|-------------|--------|
| `ids: null` | Accepted; returns every domain on the server |
| `accountId` omitted from the request | Accepted |
| Argument fields in the response | `accountId`, `list`, `notFound` |
| `state` in the response arguments | Absent. Management `get` responses do not follow the standard JMAP shape exactly |
| `list` | An array. Each item has the string fields `id` and `name` |

Values of `accountId` and `notFound` were not recorded. Top-level fields of the response other than `methodResponses` were also not recorded.

### Error responses

Stalwart reports permission and credential problems in three distinct ways:

| Situation | HTTP status | Body | SDK result today |
|-----------|-------------|------|------------------|
| Unissued API key | 401 | JSON object with the fields `type`, `title`, `status`, `detail`; `type` is `about:blank` | `*APIError`, matches `ErrUnauthorized` |
| Key without the sign-in permission | 403 | Same object shape: `title` is `Forbidden`, `detail` is "You do not have enough permissions to access this resource." | `*APIError`, matches `ErrForbidden` |
| Signed-in key without the method permission | 200 | One method response named `error`; its arguments have the fields `type` (value `forbidden`) and `description` | `*MethodError` with `Type` `forbidden`, matching `ErrForbidden` (M3-S1) |

The third form matters most. An HTTP-level error check does not detect it, so a caller that only checks HTTP status would treat a denied request as success. From M3-S1, `callJMAP` reports it as a `*MethodError`, and the integration test `TestIntegration_NoPermissionKey` asserts this against the real server.

## Domain read operations (M3-S2)

The SDK's `Domains().List` and `Domains().Get` send these requests. The integration tests `TestIntegration_DomainsList`, `TestIntegration_DomainsGet`, `TestIntegration_DomainsGetUnknown`, and `TestIntegration_DomainsListNoPermission` passed against v1.0.1.

| Request | Expected result | Status |
|---------|-----------------|--------|
| `x:Domain/get` with `ids: null` and `properties: ["name"]` | `list` of every domain | Verified (M2) |
| `x:Domain/get` with `ids: ["<id>"]` for an existing domain | `list` with that domain | Verified (M3-S2) |
| `x:Domain/get` with `ids: ["<id>"]` for an unknown domain | Empty `list`; the ID in `notFound`. The SDK returns `ErrNotFound` | Verified (M3-S2) |
| `x:Domain/get` without `sysDomainGet` | Method-level `forbidden` error | Verified (M2) |

A field probe (`TestIntegration_DomainFieldProbe`) requests the other documented `Domain` properties and logs which the server returns. Only the field names are recorded. On the test server, the probe returned all 12 candidate properties for the first domain: `aliases`, `allowRelaying`, `catchAllAddress`, `certificateManagement`, `createdAt`, `description`, `dkimManagement`, `dnsManagement`, `enable`, `reportAddressUri`, `subAddressing`, and `name`. The probe checks key presence only, not values or value types, and it checked one domain. A field is added to the SDK only after its value type is checked across all domains.

## Domain write operations (M3-S3)

Observed with `x:Domain/set` on v1.0.1, using a write key with `sysDomainCreate`, `sysDomainUpdate`, and `sysDomainDestroy`, on disposable subdomains of a domain that already existed on the test server.

| Request | Observed result | Status |
|---------|-----------------|--------|
| Create with `{"create": {"n1": {"name": ...}}}` | Response fields `accountId` and `created`; the created object has only `id` | Verified |
| Create with a name that already exists | `notCreated` entry of type `primaryKeyViolation`, blaming `name` | Verified |
| Create with no `name` | `notCreated` entry of type `validationFailed`, with a `validationErrors` field | Verified |
| Create with an empty `name` | `notCreated` entry of type `invalidPatch`, blaming `name`, description "Invalid value for property." | Verified |
| Create with a name under the reserved `.invalid` top-level domain | `invalidPatch`, blaming `name` | Verified |
| Create with a name that contains spaces | Accepted. The server does not check the characters of a name, so the SDK must validate names before it sends them | Verified |
| Update `description` (string) and `enable` (boolean) with `{"update": {"<id>": {...}}}` | Response fields `accountId` and `updated`; the entry is `null`. Both values read back, and `enable` reads back as a boolean | Verified |
| Create with a key that can sign in but has no domain permissions | HTTP 200 with a method-level `forbidden` error, as for reads | Verified |
| Destroy a freshly created domain with default settings | Not destroyed: `notDestroyed` entry of type `objectIsLinked`, with `objectId` and `linkedObjects` fields. `linkedObjects` is a list of `{"object": "<type>", "id": "<id>"}`; on the test server the one entry was a `DkimSignature`. By default a new domain has `dkimManagement` of `Automatic`, which generates that signature. A domain whose name had spaces was destroyed without this error | Verified |
| Create with `dkimManagement` set to `{"@type": "Manual"}` | Accepted, read back as `Manual`, and destroyed in one call with no linked objects (`TestIntegration_DomainWriteLifecycle`, 2026-11-26) | Verified |
| Update or destroy an unknown ID of the same form as a real ID | `notUpdated` or `notDestroyed` entry with only a `type` field, `notFound` | Verified |
| Update or destroy an ID that is not shaped like a server ID | The ID appeared in neither the success nor the rejection maps, so the request was silently dropped | Verified, and the reason the tests use realistic IDs |

Domain IDs on the test server are a single lowercase letter. Other objects have longer IDs. The SDK must not assume an ID's length or character set.

### Exported write operations (M3-S3)

The exported `Domains().Create`, `Update`, and `Delete` are implemented, with unit tests against a local server, and verified against Stalwart 1.0.1:

- `Delete` removes a linked `DkimSignature` with `x:DkimSignature/set` and a `destroy` call, then destroys the domain. Verified by `TestIntegration_DomainsWriteOperations` (2026-11-26). Without the "Signatures Management: Destroy signatures" permission, the server returns a method-level `forbidden` error ("You are not authorized to create, update or destroy objects of this type"), not an unknown-method error.
- `Delete` refuses to remove any other linked type and returns a `*LinkedObjectsError` without removing anything. This is by design, so no test on the server is needed to confirm the refusal itself.
- `Create` validates names before sending them. Stalwart accepts names with spaces, so the SDK's rules are stricter than the server's. The rules are the SDK's own, not Stalwart's.

### Domain field value types

The read-only test `TestIntegration_DomainValueTypes` records the JSON type of each documented property across the six domains that were on the test server. It logs types and counts, never values.

| Property | Observed type |
|----------|---------------|
| `name` | string |
| `enable` | boolean |
| `description` | string, or `null` when unset |
| `aliases` | object (empty on every domain, so the shape of an entry is unknown) |
| `createdAt` | string, an RFC 3339 timestamp |
| `catchAllAddress` | `null` on every domain, so the type of a set value is unknown |
| `subAddressing` | object with `@type` `Enabled` |
| `allowRelaying` | boolean |
| `reportAddressUri` | string |
| `certificateManagement` | object with `@type` `Manual` |
| `dkimManagement` | object with `@type` `Automatic` (or `Manual`, set on create) |
| `dnsManagement` | object with `@type` `Manual` |

The SDK exposes a property only when its type is confirmed. Properties that are `null` or empty on every domain stay unexposed until a value has been seen.

## Account read operations (M4-S1)

Observed with `x:Account/get` on v1.0.1, using a read key with the account read permission, on a server with five accounts. The probe `TestIntegration_AccountProbe` logs field names, value types, and counts only.

| Observation | Result |
|-------------|--------|
| Request with `ids: null` and no `properties` | Accepted; returns every account |
| Response fields | `accountId`, `list`, `notFound`, the same shape as the domain get |
| Account fields | `@type`, `aliases`, `createdAt`, `credentials`, `description`, `domainId`, `emailAddress`, `encryptionAtRest`, `externalId`, `id`, `locale`, `memberGroupIds`, `memberTenantId`, `name`, `permissions`, `quotas`, `roles`, `timeZone`, `usedDiskQuota` |
| `@type` | String. All five accounts are `User`. No group accounts were present |
| `name` | String. No account name contains `@`, so it is the local part |
| `emailAddress` | String. On every account it equals `name@<domain name>` |
| `domainId` | String. Each value matches a domain on the server |
| `credentials` | Object on every account. Its contents are not recorded, and the SDK must not expose them |
| `description`, `timeZone` | String or `null` |
| `externalId`, `memberTenantId` | `null` on every account |
| `usedDiskQuota` | Number |
| `roles` | Object with `@type` `Admin` (one account) or `User` (four accounts) |
| `permissions` | Object with `@type` `Inherit` |
| `encryptionAtRest` | Object with `@type` `Disabled` |
| `memberGroupIds`, `quotas`, `aliases` | Empty objects on the accounts that were probed |

`x:Mailbox/get` answers with the method error `unknownMethod`. In hindsight that name was wrong: the `x:` prefix belongs to Stalwart's management objects, while standard JMAP Mail (RFC 8621) uses `Mailbox/get` with no prefix, under the `urn:ietf:params:jmap:mail` capability that the session advertises. That method has not been probed yet. Mailbox access validation is M4-S5, and mailboxes remain an essential part of M4.

### Exported account read operations (M4-S2)

The exported `Accounts().List` and `Accounts().Get` are implemented, with unit tests against a local server, and verified against Stalwart 1.0.1 on 2026-12-03. `List` returned the server's 5 accounts (all type `User`), `Get` returned the same account `List` reported, an unknown ID returned `ErrNotFound`, and a key without `sysAccountGet` was denied with a method-level `forbidden`:

- Both send `x:Account/get` with an explicit property list: `@type`, `name`, `emailAddress`, and `domainId`. The `credentials` property is never requested, so credential material never reaches the SDK. A unit test decodes the raw request body and fails if it asks for credentials.
- `Account` exposes `ID`, `Type`, `Name`, `EmailAddress`, and `DomainID`, all verified string fields from the M4-S1 probe.
- Accounts of every reported type are returned, including non-user accounts; callers filter on `Type` (gate G1). Only `User` accounts have been observed so far.
- `Get` returns `ErrNotFound` for an unknown ID and validates the ID locally, like `Domains().Get`.

## Documented but not verified

Stalwart's documentation (not yet checked against this server) describes:

- `x:Domain/set` for create, update, and destroy, requiring `sysDomainCreate`, `sysDomainUpdate`, and `sysDomainDestroy`. Create and update are verified (see above). Destroy is blocked while objects such as a DKIM signature are linked to the domain.
- `x:Domain/query`, requiring `sysDomainQuery`.
- `/.well-known/jmap` redirecting to `/jmap/session`. The SDK does not follow redirects, so it uses `/jmap/session` directly.

None of these are used by the SDK until they are validated.

## Limits of this validation

- One Stalwart version and one configuration were tested. Other versions are unsupported until validated.
- Domain write operations were exercised on disposable domains (M3-S3). Account writes, aliases, and mailboxes have not been exercised.
- Basic authentication was not tested.

## Reproducing

See [testing.md](testing.md) for the environment variables, key setup, and the command:

```bash
go test -tags=integration -count=1 -v -run TestIntegration .
```
