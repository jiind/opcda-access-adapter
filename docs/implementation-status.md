# Implementation status

The scoped implementation includes HTTP, gRPC, OPC UA, and MCP. There is no
public release yet. The callback lifetime fix passed Windows regression tests
and 200 rapid subscription cycles against Graybox. The local Windows
destructive review remains open.

This page summarizes current coverage and release prerequisites.

## Completed scope

| Area | Current state | Reference |
|---|---|---|
| DA runtime | Local COM, Browse, device Read, typed Write, reconnect, limits, and cleanup | [Architecture](architecture.md) |
| HTTP/JSON v0 | Status, Browse, Read, Write, and item properties | [HTTP API](frontend/http/README.md) |
| gRPC | Typed unary operations and server-streaming Subscribe | [gRPC API](frontend/grpc/README.md) |
| DA Subscribe core | One DA group per subscription, non-blocking callbacks, coalescing, explicit invalidation | [Architecture](architecture.md#subscriptions) |
| OPC UA | Browse, Read, Write, properties, Subscriptions, and MonitoredItems; `SecurityPolicy None` | [UA overview](frontend/opcua/README.md) |
| MCP stdio | Nine DA tools, explicit selection, bounded stdio, group ownership, and EOF cleanup | [MCP API](frontend/mcp/README.md) |
| Setup | Registration-only detection, explicit configuration, foreground execution, LocalService for network frontends | [Setup](operations/setup.md) |
| Item properties | DA queries and UA Table A.1 mapping | [ADR-0018](design/adr/0018-da-item-properties.md) |
| SAFEARRAY | Shape-preserving Read/Write and frontend encodings. On 386 and amd64, the fixture covered zero-based `VT_I4` and `VT_BSTR` vectors and two-dimensional `VT_I4` arrays with signed lower bounds | [Fixture result](validation/compatibility.md#recorded-result-safearray-round-trips) |
| Distribution tooling | Windows archives, checksums, version metadata, attestations; no published release | [Release procedure](operations/releasing.md) |

HTTP remains the default. MCP is inactive until selected explicitly. Write is
disabled by default. Each process serves one local DA source through one frontend.

Guided setup prints the selected service endpoint and the saved MCP launch
settings. Foreground network runs and Windows services report listener startup
and DA connection changes separately. Windows services retry pending startup
and connection records when the Event Log write fails. For an automatically
assigned port, both Windows Service installation commands use the current
listener-started record to show the assigned address. On a listener bind
failure, they report the selected frontend and address, the Windows error,
and the Application Event Log source.

Configuration loading rejects duplicate field aliases and malformed Unicode.
UTF-8 files with a byte-order mark are accepted.
Setup and configuration loading validate the advertised OPC UA TCP endpoint
before creating a configuration file or starting a listener. The Windows
fixture passed four refusal cases in all three entry points on 386 and amd64.
[Advertised endpoint result](validation/compatibility.md#opc-ua-advertised-endpoint-url-validation)

OPC UA configuration keeps the application and source namespace URIs
distinct from each other and from the standard OPC UA namespace. On 386 and
amd64 the Windows fixture verified all three refusal cases through guided
setup, saved foreground run, and service installation.
[Namespace URI result](validation/compatibility.md#opc-ua-namespace-uri-validation)

The OPC UA listener checks the requested resource before acknowledging Hello
and returns `Bad_TcpEndpointUrlInvalid` for malformed or unrecognized URLs.
The 386 and amd64 fixture jobs observed connection closure after all three
refusals and completed a DA Read after a valid host alias.
[Hello result](validation/compatibility.md#opc-ua-hello-endpoint-resource-validation)

The OPC UA frontend enforces `CreateSession.MaxResponseMessageSize` per
session, including after reactivation. An oversized body returns
`Bad_ResponseTooLarge` as a ServiceFault. A refused CreateSession frees its
slot, oversized Browse replies preserve continuation points, and Write checks
the fixed result size before calling DA. The pinned DA fixture passed
repeated CreateSession refusals, a reduced Read on the same session, and a
large Read on another session on one SecureChannel on 386 and amd64.
[Windows result](validation/compatibility.md#opc-ua-session-response-body-limit)

The OPC UA listener routes asynchronous Publish send failures through
transport termination. It sends protocol errors as the final frame,
cancels pending Publish work, and releases the channel slots. A live session
can be reactivated on a fresh channel and retain its existing subscriptions.
[Transport termination](frontend/opcua/protocol.md#transport-termination)

Held OPC UA Publish requests honor the client's nonzero `timeoutHint`. A
request that expires returns `Bad_Timeout` without consuming a notification.
Regression tests check the matching request handle, continued Reads on the
channel, and notification delivery on a subsequent Publish.
When the last held Publish completes, the listener restores the ordinary read
timeout for an idle connection. A loopback regression verifies both deadlines.
The session registry tracks a held request and captures its termination signal
in one operation. Closing a session answers a held Publish with
`Bad_SessionClosed` and the original request handle.
Pipelined Publish requests consume ready notifications in their arrival order
within each session. When the connection's request limit is reached, the
oldest waiting Publish receives `Bad_TooManyPublishRequests` and releases a
slot for the new request.
[Publish behavior](frontend/opcua/subscriptions.md#publish)

HTTP and MCP Write require JSON strings for `VT_BSTR` and explicit lower
bounds for arrays. Array Write accepts the Read value object with a matching
declared VARTYPE. Array dimensions must fit signed 32-bit indices. A
recognized connection loss during branch ID lookup enters
the DA runtime's reconnect path.

Batched Read and Write use available DA item registrations in request order.
A failed registration leaves room for the next unattempted ItemID. Repeated
ItemIDs share one registration and retain their individual result positions.

gRPC Subscribe reports the full DA revised update rate, including rates above
the one-hour request limit.
[Revised rate regression](validation/compatibility.md#grpc-subscribe-revised-update-rate)

gRPC Subscribe checks the DA group's invalidation signal before starting a
`created` or `update` send. A group that already ended produces `Aborted`.
[Stream invalidation regression](validation/compatibility.md#grpc-subscribe-invalidation-before-send)

When the runtime detects a DA disconnect, it reports `disconnected`, rejects
new DA operations, and invalidates every group before the first COM release.
If COM cleanup triggers the watchdog, the runtime remains degraded until
restart.
[DA group invalidation order](validation/compatibility.md#da-group-invalidation-before-com-cleanup)

Watchdog degradation and shutdown end active subscription handles before
the DA thread completes COM cleanup. A group awaiting handoff is released
if the runtime becomes unavailable during setup.
[Runtime termination regression](validation/compatibility.md#da-subscription-invalidation-on-runtime-termination)

The DA thread dispatches Windows messages between bounded batches of queued
DA commands. The message pump also limits each pass, so command and release
work can resume while messages remain queued.
[STA dispatch regression](validation/compatibility.md#sta-message-dispatch-with-queued-da-work)

When the DA thread stops, waiting Browse, Read, Write, and property calls
return. Queued requests that were never dispatched report
`RUNTIME_UNAVAILABLE`. A completed DA response remains available to its caller.
[Runtime stop response regression](validation/compatibility.md#da-command-responses-after-runtime-stop)

An initial connection or reconnect checks the runtime state before it starts
and again before it publishes connected capabilities. An attempt already in
progress preserves a concurrent shutdown or watchdog state. Late watchdog
notification preserves the final stopped state.
[Connection state regression](validation/compatibility.md#da-connection-state-during-runtime-termination)

Once shutdown starts, pending DA commands are left unstarted. The DA thread
can finish the active call and publish its result. Completed cleanup releases
the pending command queue, so stopped status reports zero queued commands.
[Shutdown queue regression](validation/compatibility.md#da-command-queue-during-shutdown)

DA shutdown retires the Windows wake event before it completes. A delayed
wake request after retirement proceeds to the caller's completion wait.
[Wake event lifecycle](validation/compatibility.md#da-wake-event-during-runtime-shutdown)

Subscribe returns an already published DA setup failure when shutdown
completes before the caller receives it. A request with no setup response
returns `RUNTIME_UNAVAILABLE`.
[Subscribe shutdown response regression](validation/compatibility.md#da-subscribe-response-after-runtime-shutdown)

OPC UA nodes report the element `DataType` and array `ValueRank` once the
source provides the canonical VARTYPE. Array Write remains unsupported.
OPC UA scalar Write preserves the known canonical DA VARTYPE across Browse
and refreshes it when a later Read or notification reports a change.
OPC UA keeps DA item access rights across Browse refreshes in the same
connection generation. After reconnect, Read, Write, and explicit monitor
creation use rights from the new connection as the source reports them.
[Access rights result](validation/compatibility.md#opc-ua-browse-refresh-and-item-access-rights)

OPC UA Browse refreshes known nodes at the configured address-space limit.
Concurrent branch updates share one node budget. A response that exceeds it
leaves the previously populated branch intact.
[Browse limits](frontend/opcua/address-space.md#bounds-and-freshness)

The asyncua interoperability suite checks that a negative Read `maxAge`
returns `Bad_MaxAgeInvalid`. At zero and the signed 32-bit maximum, it checks
that Read returns a Good Float with a source timestamp from the scripted source.
[Read maxAge](frontend/opcua/address-space.md#maxage-on-a-read)

## Validation achieved

| Evidence | What it establishes | Limit |
|---|---|---|
| OPC Foundation DA 2.05a fixture, 386 and amd64 | Scoped COM operations, failures, reconnect, subscriptions, frontends, and soak | One source-built fixture |
| Guided Windows Service | HTTP, gRPC, and OPC UA service-mode DA access, separate startup records, and cleanup on both architectures | LocalService with the pinned fixture. [Executed results](validation/compatibility.md#guided-setup-and-windows-service-result) |
| Graybox Gray Simulator 1.7.9.701, x86 | HTTP and gRPC operations and recovery, OPC UA Write and subscriptions, MCP tools and repeated group cleanup, guided setup and Service lifecycle | HTTP LocalService activation received COM access denied. [Executed results](validation/compatibility.md#graybox-four-frontend-validation-on-2026-11-28) |
| asyncua, open62541, OPC Foundation .NET | UA client behavior over a scripted DA source; all three gated in CI | No DA-side or conformance proof |
| asyncua 2.0.1 with the DA 2.05a fixture | Automatic session reactivation, subscription recreation, and live Float delivery on 386 and amd64 | One client version and one fixture. [Executed results](validation/compatibility.md#asyncua-automatic-reactivation-with-a-live-da-source) |
| MCP stdio | Independent Python client on both architectures, including same-session recovery, explicit resubscription, and group release | Pinned fixture and one stdio client. [MCP results](validation/compatibility.md#recorded-result-mcp-stdio-and-opc-foundation-fixture) |
| OPC UA shared ItemID | Two client handles receive initial, changed, and restored values from the same fixture item on both architectures. A repeated handle is refused in the same request | One writable scalar fixture item. [Subscription result](validation/compatibility.md#opc-ua-subscription-result) |
| SAFEARRAY notifications | gRPC and MCP carried changed and restored vectors and two-dimensional Int32 arrays. OPC UA Publish carried zero-based arrays and returned `Bad_NotSupported` for nonzero lower bounds. Both architectures passed | [Array results](validation/compatibility.md#two-dimensional-arrays-and-signed-lower-bounds) |
| Optional DA interfaces | Both architectures passed two profiles. Known ItemID Read and typed Write worked in both, and the frontends reported unavailable Browse, properties or callbacks explicitly | [Fixture results](validation/compatibility.md#recorded-result-optional-da-interfaces) |
| Windows unit and ABI tests | Both architectures, memory layouts, VARIANT/BSTR/SAFEARRAY handling | Unit coverage is not source interoperability |

[Compatibility evidence](validation/compatibility.md) records exact versions, commits,
run links, resource deltas, and scenario limits. It remains the authority for
executed compatibility claims.

The [current Windows execution record](validation/compatibility.md#current-windows-execution-record)
lists the tested revisions, artifact hashes, and workflow runs for the Graybox
laptop and the two-architecture OPC Foundation fixture. The Graybox rerun
passed all four foreground frontends and the one-slot Read regression. A
failed ItemID kept its native HRESULT, both copies of the valid item succeeded,
and a new item was refused once the cache filled. The record also captures
the earlier MCP probe assertion and the matching Quality, timestamp presence,
and HRESULT observations from HTTP and MCP.

Failed DA Read and callback samples retain the source HRESULT and any known
canonical VARTYPE and access rights. The actual VARTYPE and value metadata
are absent for the failed sample. The Windows callback regression separates
a failed item from a defined `VT_EMPTY` in the same batch.
[Read denial result](validation/compatibility.md#failed-da-read-sample-metadata)

When a DA item succeeds and its value cannot be decoded, the core preserves
the sample's raw Quality and timestamp alongside the adapter error. HTTP,
gRPC, and MCP expose the metadata with the item result. OPC UA returns the
source timestamp when requested. [Undecoded samples](validation/compatibility.md#da-sample-metadata-when-value-decoding-fails)

An item-level `OPC_E_INVALIDHANDLE` retires the matching cached Read or Write
registration. The current request returns its original result. A later
explicit request can register that ItemID again, using the freed slot.
[Handle revalidation results](validation/compatibility.md#invalid-cached-item-handles)

OPC UA uses the ordered DA registration result to refresh an item's canonical
type and access rights, including after re-registration on the same connection.
Read and Write carry the registration metadata. A delayed sample from an older
DA group leaves the latest registration in effect.
[Access refresh tests](validation/compatibility.md#opc-ua-access-rights-after-da-re-registration)

An item-level invalid handle clears the retired registration's OPC UA type
and access metadata. This lets the next explicit Read or Write reach DA
with the current type. An invalid handle from an older registration leaves
metadata from a newer one in effect.

Retiring or replacing the canonical type also clears the discovered OPC UA
properties. The previous `EURange` cannot authorize a new percent deadband,
and an in-flight discovery cannot restore the previous property inventory.
[Property retirement tests](validation/compatibility.md#opc-ua-item-properties-after-da-registration-changes)

An OPC UA item uses the canonical type and value rank of the current DA
connection. After reconnect, a new explicit Write can supply the replacement
type and a later Browse can map the properties of the new registration.
[Reconnect type tests](validation/compatibility.md#opc-ua-item-types-after-da-reconnect)

AddItems, Read, and Write pin their request buffers and COM output
addresses during the call. The Windows regression grows the Go stack
before the test callback reads the buffers and returns the results.

Subscription setup, Browse, property calls, and local registration
enumeration also preserve Go buffer addresses across COM reentry. Native
regressions exercise a configured deadband and the source's revised rate,
a Browse result and its end-of-enumeration signal, and a mixed property
result. [COM reentry coverage](validation/compatibility.md#com-reentry-in-setup-and-discovery)

The real-DA fixture's guided service checks verify both startup records after
the Application Event Log record ID captured before installation. The 386 and
amd64 jobs passed occupied-listener rollback, same-config retry, and duplicate
service-name refusal for HTTP, gRPC, and OPC UA. The HTTP case also verified
that an existing Event Log source survived a failed installation. On both
architectures, guided setup and direct installation printed Winsock code
`10048` with the failed listener and event source for each frontend.
[Service rollback result](validation/compatibility.md#windows-service-startup-rollback-and-retry)

HTTP and gRPC service setup and direct reinstall passed automatic port
assignment checks on 386 and amd64. Each printed address matched the active
listener and its startup event and served a real DA Read.
[Assigned port result](validation/compatibility.md#windows-service-automatic-port-assignment)

The Windows laptop reran the previously blocked builds and verified all four
Graybox foreground frontends. Temporary services passed start, stop and
restart. Graybox HTTP service activation under LocalService returned access
denied. [Laptop result](validation/compatibility.md#follow-up-rerun-with-smart-app-control-temporarily-disabled)

OPC UA Publish keeps one unsent notification per monitored item across response
limits. Deleting an item clears its pending notification. A DA disconnection
replaces unsent values with `Bad_NotConnected`. The fixture passed with a
one-notification Publish limit on both architectures.
[Subscription result](validation/compatibility.md#opc-ua-subscription-result)

The DA thread retains ownership of a new subscription until the caller
receives it. A request that ends before delivery leaves the group with the
DA thread for invalidation and release. The fixture passed 24 deadline trials
per architecture with zero active groups after each trial.
[Subscribe result](validation/compatibility.md#phase-7-da-subscribe-core-result)

Each live DA subscription has one release slot. A full ordinary command queue
can still accept a release, and DA-thread cleanup continues after the caller
stops waiting. The Windows regression fills the queue, cancels the release
wait, and checks that the group is invalidated and its slot freed.

OPC UA direct Value Reads, Writes, and monitored item creation release a
provisional address-space slot when the source cannot confirm the ItemID.
A later valid ItemID can use the slot. A successful Write or an accepted
DA monitored-item registration confirms the node before any sample arrives.
Read registration metadata confirms the node even when decoding the value
fails. [Direct item tests](validation/compatibility.md#opc-ua-direct-read-with-a-one-node-budget)

OPC UA Publish chooses among ready subscriptions by priority and rotates
those of equal priority. Each subscription uses its own revised publishing
interval to determine when a keep-alive is due. Both fixture architectures
delivered lower priority data while a higher priority subscription was idle.
[Subscription result](validation/compatibility.md#opc-ua-subscription-result)

An empty OPC UA subscription accepts a new DA group deadband after a failed
first create or deletion of its final monitored item. Both cases have
regression coverage.

DA group updates are bound to the existing group's connection generation.
After source loss, OPC UA item deletion leaves the subscription awaiting an
explicit create request. Explicit creation discards pending values from the
invalidated connection. The DA fixture rejected a replacement from the old
generation on both architectures before an explicit Subscribe delivered again.
[Subscribe result](validation/compatibility.md#phase-7-da-subscribe-core-result)

OPC UA monitored item creation reports DA registration failures in request
order. Read denials are delivered through Publish. A candidate group that
would lose a live readable item is released and the current group continues
to deliver. Both fixture architectures rejected an unknown ItemID and
published the valid item in the same request.
[Subscription result](validation/compatibility.md#opc-ua-subscription-result)

An OPC UA item deletion that fails to replace a live DA group preserves the
current monitors and pending notifications. The client receives the failure
and can retry the deletion. Deleting a monitor with no change to active DA
registrations reuses the current group, including when the group limit is
reached. These paths have regression coverage.

The Windows fixture passed a DA outage within one OPC UA session on 386 and
amd64. Read and Publish carried no stale values. The source returned a live
value after reconnect, the refused Write was absent, and notifications resumed
after explicit monitor creation.
[Recovery result](validation/compatibility.md#opc-ua-recovery-within-one-session)

The Windows 386 and amd64 fixtures also passed explicit OPC UA transport
reactivation with the DA source still connected. The new SecureChannel
recovered the unacknowledged notification with Republish and received the
next pending notification from the original subscription.
[Transport reactivation result](validation/compatibility.md#opc-ua-transport-reactivation-with-a-live-da-source)

The Windows 386 and amd64 fixture jobs passed asyncua 2.0.1 automatic
recovery after a transport interruption. The client reused its session,
recreated its subscription, observed a live Float change and restoration,
and deleted the recreated subscription.
[asyncua recovery result](validation/compatibility.md#asyncua-automatic-reactivation-with-a-live-da-source)

The real-DA gRPC probe passed on Windows 386 and amd64. Subscribe delivered
the exact changed and restored scalar values. During an outage, the same
client observed Read and Write refusal and stream invalidation. Explicit
resubscription after recovery delivered the current value, and cancellation
released the group.
[Stream recovery result](validation/compatibility.md#grpc-recovery-within-one-client-connection)

OPC UA clamps publishing intervals before converting them to durations.
Large positive requests use the configured maximum. The expiry check uses
the full UInt32 lifetime count without prematurely releasing the DA group.
Both cases have regression coverage.

OPC UA Browse applies the configured page limit across the UInt32 request
range. CreateSession uses its configured timeout bounds and stores the
negotiated duration for idle expiry. Regression tests cover oversized
requests, positive fractional timeout bounds, and expiry at the negotiated
boundary.

OPC UA property discovery refreshes when Read learns a new canonical VARTYPE.
The Browse cache uses the exact NodeID and DA connection generation. Refreshing
a parent preserves its unchanged children's discovered descendants, item type,
and properties in the same connection. New connections supply their own
property inventory and scan rate before OPC UA uses them for sampling and
percent deadbands.
[Browse and property refresh result](validation/compatibility.md#opc-ua-browse-and-property-refresh)

Concurrent OPC UA branch and property requests share a source discovery result,
including its failure status. Regression tests also cover cancellation of a
waiting request and a fresh attempt after a failure.
[Shared discovery result](validation/compatibility.md#opc-ua-shared-browse-and-property-discovery)

An OPC UA parent Browse retires removed or replaced folders and their
descendants, freeing their address-space slots. A folder that reappears with
the same NodeID receives a fresh Browse independently of any earlier request.
Known DA variables remain addressable by ItemID.
[Branch removal result](validation/compatibility.md#opc-ua-removed-and-reintroduced-browse-branches)

OPC UA Browse reports DA failures when fetching EU Type or Scan Rate
and retries discovery on the next request. An individual property HRESULT
still allows the other facts from a successful call to be applied.
[Property lookup result](validation/compatibility.md#opc-ua-retry-after-property-value-lookup-failure)

OPC UA discovery refreshes vendor property names and types at their existing
NodeIDs and retires properties removed from the source inventory. A replacement
can reuse retired slots, including after a DA reconnect.
[Property inventory result](validation/compatibility.md#opc-ua-vendor-property-refresh-and-retirement)

OPC UA property Write uses the exact ItemID discovered in the current DA
connection. A stale property mapping returns `Bad_NotConnected`, including
when the connection changes before a queued Write reaches the DA thread.
[Property Write result](validation/compatibility.md#opc-ua-property-write-after-a-da-connection-change)

DA property calls report `RUNTIME_UNAVAILABLE` if a queued request reaches
a disconnected session. A confirmed absence of `IOPCItemProperties` returns
`PROPERTIES_UNSUPPORTED`.
[Property availability checks](validation/compatibility.md#da-property-calls-during-disconnect)

The OPC UA source folder uses a numeric NodeID when its configured name
starts with a DA node identifier prefix or falls outside the UA string
identifier bounds. It uses the configured text as DisplayName and uses
`Source` as BrowseName when the configured text falls outside the
QualifiedName bounds.
[Source folder identity](validation/compatibility.md#opc-ua-source-folder-identity)
· [Configured name result](validation/compatibility.md#opc-ua-configured-source-folder-browsename)

OPC UA branch identifiers encode the exact path segments and source ItemID
without Unicode control characters. A long identity uses a bounded digest
and resolves through the active branch. Earlier branch identifiers are
accepted for branches with a matching path and ItemID.
[Branch identifier result](validation/compatibility.md#opc-ua-branch-identifier-encoding)

OPC UA mapped and vendor property NodeIDs stay within the string identifier
bounds and keep the exact DA owner and property binding. Earlier property
identifiers still support direct Read.
[Property identifier result](validation/compatibility.md#opc-ua-property-identifier-encoding)

OPC UA publishes bounded NodeIDs for DA items with long ItemIDs or control
characters. Direct Read and Browse resolve the same variable. Source calls
use the exact ItemID and obtain access rights from the active connection.
[Item identifier result](validation/compatibility.md#opc-ua-item-identifier-encoding)

An OPC UA item addressed directly has a bounded initial BrowseName and uses
its exact DA ItemID as DisplayName. Browse attaches the source's name to the
same variable when it discovers the item.
[Direct BrowseName result](validation/compatibility.md#opc-ua-browsename-before-source-discovery)

Vendor properties have unique bounded BrowseNames within their owning item.
A supplied DA description is the DisplayName, and property Read uses the
same DA owner and PropertyID.
[Vendor property name result](validation/compatibility.md#opc-ua-vendor-property-browsenames)

DA branch and item names outside the OPC UA QualifiedName bounds use an
encoded BrowseName in the local server namespace. The display name, DA
Browse path, and ItemID use the exact source text.
[DA BrowseName result](validation/compatibility.md#opc-ua-browsenames-from-da-discovery)

OPC UA Browse validates each description before DA discovery. Request errors
keep their operation-level status alongside the results for valid descriptions.
[Browse validation result](validation/compatibility.md#opc-ua-browse-validation-before-discovery)

OPC UA Browse publishes one reference per distinct DA child in each branch.
BrowseNext follows first-occurrence order.
[Browse reference result](validation/compatibility.md#opc-ua-unique-da-browse-references)

A new OPC UA Browse uses the names currently reported by the target node,
including when another DA branch discovered the same ItemID. BrowseNext
uses the descriptions captured by its original Browse.
[Shared item name result](validation/compatibility.md#opc-ua-browse-names-for-shared-da-items)

The DA core, gRPC, and OPC UA require percent deadbands in the numeric range
from 0 through 100. The staged analog fixture passed on Windows 386 and amd64
with EURange discovery, filter refusal, source notification suppression and
delivery, and restoration.
[Analog fixture result](validation/compatibility.md#opc-ua-analog-properties-and-percent-deadband)

## Release blocker and next work

1. Create the isolated local Windows environment.
2. Complete the [destructive review](validation/local-vm-destructive.md): COM
   launch/access/RunAs failures, load, resource bounds, reboot, both architectures,
   and cleanup. GitHub-hosted results do not satisfy this gate.
3. Record evidence for the revision proposed for release, then complete the
   [release checklist](operations/releasing.md#publishing).

Further compatibility work includes more SAFEARRAY element types and shapes,
more authorized vendor installations, and vendor-specific disconnect
HRESULTs. UA Expert remains untested. Signed/encrypted UA policies,
new source protocols, storage, and a plugin framework are outside the current
scope, not unfinished implementation phases.

## Operational limits

- A permanently blocked COM call cannot be recovered by killing its owning
  thread. The runtime reports degraded state and requires process restart.
- A vendor-specific HRESULT is not guessed to mean disconnect. Add one only
  after observing it and updating the reconnect decision.
- Service access depends on the source accepting LocalService and scoped COM
  permissions. Setup does not grant permissions or run the service as LocalSystem.
- UA is for local interoperability only. Its standard departures and information
  losses are listed in the [mapping reference](frontend/opcua/data-access.md).

## Development checks

The PR gate includes quality, specification, interoperability, release-package,
Windows build and test, and OPC Foundation DA fixture checks. Check the
applicable results for a candidate with `gh pr checks`.

The specification check retries temporary HTTP responses twice and checks
the reviewed SHA-256 digest for each successful download. The retry and
digest checks run as part of CI.
