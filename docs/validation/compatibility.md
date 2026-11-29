# Compatibility Matrix and Validation Procedure

## Find an executed result

| Evidence | Record |
|---|---|
| Latest completed Windows runs | [2026-11-29 execution record](#current-windows-execution-record) |
| SAFEARRAY round trips against the fixture | [Array result](#recorded-result-safearray-round-trips) |
| Two-dimensional SAFEARRAYs with signed lower bounds | [Array shape result](#two-dimensional-arrays-and-signed-lower-bounds) |
| Sources without optional DA interfaces | [Optional interface result](#recorded-result-optional-da-interfaces) |
| MCP stdio against the fixture | [MCP result](#recorded-result-mcp-stdio-and-opc-foundation-fixture) |
| Four frontends on the Windows Graybox installation | [2026-11-28 validation](#graybox-four-frontend-validation-on-2026-11-28) |
| One installed third-party DA server | [Graybox result](#recorded-result-graybox-gray-simulator) |
| Source-built DA fixture | [Fixture results](#recorded-result-opc-foundation-da-205a-fixture) |
| Windows Service failed start and same-config retry | [Service rollback result](#windows-service-startup-rollback-and-retry) |
| HTTP and gRPC Windows Service automatic port selection | [Assigned port result](#windows-service-automatic-port-assignment) |
| OPC UA advertised endpoint validation | [Endpoint URL result](#opc-ua-advertised-endpoint-url-validation) |
| OPC UA namespace URI validation | [Namespace URI result](#opc-ua-namespace-uri-validation) |
| OPC UA Hello resource validation | [Connection result](#opc-ua-hello-endpoint-resource-validation) |
| OPC UA session response limit | [Session response result](#opc-ua-session-response-body-limit) |
| OPC UA transport reactivation with a live DA source | [Transport reactivation result](#opc-ua-transport-reactivation-with-a-live-da-source) |
| asyncua automatic reactivation with a live DA source | [asyncua recovery result](#asyncua-automatic-reactivation-with-a-live-da-source) |
| Two OPC UA MonitoredItems for the same DA ItemID | [Shared ItemID result](#opc-ua-subscription-result) |
| OPC UA recovery within one session | [Recovery result](#opc-ua-recovery-within-one-session) |
| OPC UA Browse refresh and item access rights | [Browse refresh result](#opc-ua-browse-refresh-and-item-access-rights) |
| OPC UA nested Browse and property refresh | [Browse and property result](#opc-ua-browse-and-property-refresh) |
| OPC UA discovery shared by multiple sessions | [Shared discovery result](#opc-ua-shared-browse-and-property-discovery) |
| OPC UA branches removed and reintroduced during Browse | [Branch removal result](#opc-ua-removed-and-reintroduced-browse-branches) |
| OPC UA retry after failure reading property values | [Property lookup result](#opc-ua-retry-after-property-value-lookup-failure) |
| OPC UA property metadata refresh and retirement | [Property inventory result](#opc-ua-vendor-property-refresh-and-retirement) |
| OPC UA Write through a property after reconnect | [Property Write result](#opc-ua-property-write-after-a-da-connection-change) |
| DA property requests queued across disconnect | [Property availability checks](#da-property-calls-during-disconnect) |
| OPC UA source folder names that overlap DA NodeIDs | [Source folder result](#opc-ua-source-folder-identity) |
| OPC UA nested and long branch identifiers | [Branch identifier result](#opc-ua-branch-identifier-encoding) |
| OPC UA property identifiers and exact owner lookup | [Property identifier result](#opc-ua-property-identifier-encoding) |
| OPC UA item identifiers and direct Read | [Item identifier result](#opc-ua-item-identifier-encoding) |
| OPC UA BrowseName before source discovery | [Direct BrowseName result](#opc-ua-browsename-before-source-discovery) |
| OPC UA vendor property BrowseName uniqueness and bounds | [Vendor property name result](#opc-ua-vendor-property-browsenames) |
| OPC UA configured source folder BrowseName | [Configured name result](#opc-ua-configured-source-folder-browsename) |
| OPC UA BrowseNames reported by DA discovery | [DA BrowseName result](#opc-ua-browsenames-from-da-discovery) |
| OPC UA Browse validation before DA discovery | [Browse validation result](#opc-ua-browse-validation-before-discovery) |
| OPC UA distinct references across Browse pages | [Browse reference result](#opc-ua-unique-da-browse-references) |
| OPC UA Browse names for shared DA items | [Shared item name result](#opc-ua-browse-names-for-shared-da-items) |
| OPC UA analog properties and percent deadband | [Analog fixture result](#opc-ua-analog-properties-and-percent-deadband) |
| gRPC recovery within one client connection | [Stream recovery result](#grpc-recovery-within-one-client-connection) |
| Independent UA clients | [Client results](#third-party-opc-ua-client-interoperability) |
| Long-running Read resource bounds | [Soak result](#long-running-resource-result) |
| Running another authorized test | [Procedure](#real-da-validation-procedure) |

Each entry identifies the revision, environment, and scope of its execution.

## Current Windows execution record

Updated 2026-11-29 KST. The table records tested revisions for each
environment. The sections below retain the earlier laptop results and their
artifact hashes.

| Environment | Tested revision and architecture | Outcome and evidence |
|---|---|---|
| Windows laptop with Graybox Gray Simulator 1.7.9.701 | `170e9b671c3c9e22626f9ae3a06fe693dc6ab0e1`. 386 for DA tests, amd64 for `--version`. | All four foreground frontends, the one-slot Read regression, and temporary service lifecycle passed. Graybox activation under the HTTP service account returned `0x80070005`. [Laptop rerun](#graybox-rerun-after-the-registration-fix) |
| Windows Server 2025 with the OPC Foundation DA 2.05a fixture pinned at `efe0d1d1` | PR #311 head `5432fe64620b59a2b44f05933af867ecb627534f`, checked out as PR merge `723bfa7`. Adapter 386 with x86 source and amd64 with x64 source. | Both jobs passed the four frontend checks, undecoded `VT_DATE` sample metadata, session recovery, and 200 Read soak iterations per architecture. [386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46237991849/job/141268177599), [amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46237991849/job/141268177365) |
| PR #311 CI | PR head above. Windows tests and cross-builds on 386 and amd64. | All eight jobs passed, including the Windows tests for registration order in SyncIO and callbacks. [PR CI](https://github.com/jiind/opcda-access-adapter/actions/runs/46237991920) |

### Graybox on the Windows laptop

The initial runs on 2026-11-29 KST used adapter revision
`42c602d5659c390bdea8779090f55e85ab50e4fd`, built with Go 1.26.0. Go tests,
vet, Windows tests, and builds passed on the tested revision. Windows build
`10.0.26300.10075` ran the operator-supplied x86 Graybox Gray Simulator file
version `1.7.9.701`. The installed server matched SHA-256
`D300C7BFE3B8F01A6ADDF08EC821D7626F75E792A7A50F6AF64CC35B030BC76B`.
The transferred adapter hashes matched the local builds. Both architectures
printed the expected revision with `--version`; the Graybox DA cases used 386.
[CI rerun](https://github.com/jiind/opcda-access-adapter/actions/runs/46167370179/attempts/2)

| Adapter architecture | SHA-256 |
|---|---|
| 386 | `3814ae8cf6ed58352a37cb96da34f7dc13c9df76f0de35e2f0f8a53ad64701b8` |
| amd64 | `fd62110b3e1f0ae0010258a4e4b7f05cd018ce8697978443f6832340232a2eb5` |

| Area | Observed result |
|---|---|
| HTTP | Browse returned 15 branches and 146 leaves. Device Read succeeded for 124 leaves and returned `UNSUPPORTED_VARTYPE` for 22 `VT_DATE` leaves. Ordered partial Read preserved `0xC0040007`. Default-disabled Write, type refusal, and a same-value `VT_BOOL` Write with readback passed. |
| gRPC | Status, root and nested Browse, ordered partial Read, properties, default-disabled Write, type and source permission errors, and typed Write passed. Subscribe delivered both changes, the source value was restored, and 24 subscribe/cancel cycles ended with zero groups. |
| OPC UA | Endpoint and session, Browse and BrowseNext release, property nodes, Read, Write restrictions, and typed change notifications passed. Republish returned the same sequence and acknowledgement removed it. Publishing disabled and resumed, the monitored item and subscription were deleted, the original value was restored, and the session and channel closed. |
| MCP stdio | The corrected full run passed all nine tools in both Write modes. Each mode completed 32 subscribe/unsubscribe cycles, returned to zero groups, and exited cleanly on EOF with an owned group. The process opened zero TCP listeners. The enabled case verified latest-per-item delivery and restored its `VT_BSTR` value. |
| Configuration | UTF-8 BOM loading, duplicate alias refusal, four explicit frontend choices, saved-file overwrite refusal, and rejection of missing or multiple source selectors and incompatible frontend fields passed. Detection left the Graybox process set unchanged. |
| Windows Service | HTTP, gRPC, and OPC UA temporary services under LocalService started, stopped, restarted their loopback listeners, and uninstalled. MCP service installation was refused. Graybox activation in the HTTP service returned `CoCreateInstance(IOPCServer)` with `0x80070005`. |

#### Graybox Device Read metadata across frontends

The first full run stopped at a combined Quality and timestamp assertion in
both MCP Write modes. A targeted rerun completed with Quality `32`, an absent
source timestamp, and HRESULT `0x00000001` through both HTTP and MCP. The
instrumented reproduction of the full sequence captured a second source state
on the same executable.

| Stage in the instrumented reproduction | Frontend | Item type | Raw Quality | Source timestamp | HRESULT |
|---|---|---|---|---|---|
| Initial foreground Device Read | HTTP | `VT_I4` | `32` | Absent | `0x00000001` |
| After gRPC and OPC UA, both MCP Write modes | MCP and an HTTP reference | `VT_I4` | `192` | Present | `0x00000000` |

The old assertion required the first set of metadata. Three further MCP
reads and the HTTP reference returned the second set in each Write mode.
The corrected full run repeated the same sequence with the same executable.
It recorded Quality `192`, a present source timestamp and HRESULT
`0x00000000` through both frontends in both Write modes. The unknown ItemID
preserved `0xC0040007`.

The [manual read probe](../../scripts/mcp/check_graybox_read.py) compares MCP
Device Read with a read-only loopback HTTP adapter using the same executable
and explicit local CLSID. It compares ItemID order, actual and canonical
VARTYPE, raw Quality, timestamp presence, access rights and both HRESULTs.
Timestamp instants can differ between successive Device Reads. The probe
prints metadata only and accepts either observed source state when both
frontends agree.

```powershell
python scripts/mcp/check_graybox_read.py --adapter .\adapter.exe --clsid '{2C2E36B7-FE45-4A29-BF89-9BFBA6A40857}'
```

#### Registration limit with a mixed Device Read

A fresh 386 HTTP process used `OPCDA_MAX_REGISTERED_ITEMS=1` with Write
disabled. It sent the following Device Reads in order.

| Request | Expected | `42c602d` | `170e9b6` |
|---|---|---|---|
| An unknown ItemID followed by two copies of `enum.color` | The unknown item returns `0xC0040007`. Both valid rows use the one available registration. | The unknown HRESULT was preserved. Both valid rows returned `REGISTERED_ITEM_LIMIT_EXCEEDED`. | The unknown HRESULT was preserved and both valid rows succeeded. |
| `enum.color` alone | The item can use the available registration or reuse its cached handle. | The read succeeded. | The read succeeded. |
| A different valid ItemID after the successful read | The full registration cache refuses another item. | `REGISTERED_ITEM_LIMIT_EXCEEDED`. | `REGISTERED_ITEM_LIMIT_EXCEEDED`. |

The revised Windows fixture script also checks the one-slot boundary with
a fresh Read and a separate same-value typed Write. It checks that an unknown
ItemID retains its HRESULT and a later valid ItemID can use the available slot.

#### Graybox rerun after the registration fix

The 2026-11-29 KST follow-up ran adapter revision
`170e9b671c3c9e22626f9ae3a06fe693dc6ab0e1`, built with Go 1.26.0, on the
same Windows build and installed Graybox executable.

| Adapter architecture | SHA-256 | Executed scope |
|---|---|---|
| 386 | `c92e60cf38612c59e7d841284597fec476ff218861750dd45d7f917a7b877fe8` | Four frontends, guided setup, temporary Service lifecycle, and the one-slot Read regression |
| amd64 | `48763905f4f374ae69788b8aff7338f5a8ce1a14e9643cf63aefad32b08c8ef6` | `--version` |

The foreground cases passed again. HTTP Browse returned 15 branches and 146
leaves, with 124 successful Device Reads and 22 explicit `VT_DATE` refusals.
gRPC finished 24 subscribe/cancel cycles with zero groups. OPC UA passed
the typed Write and notification checks. MCP passed all nine tools in both
Write modes, including 32 subscribe/unsubscribe cycles per mode and clean EOF.
The three temporary Windows Services passed start, stop, restart, and
removal. HTTP Service activation of Graybox under LocalService returned
`0x80070005` again. The laptop run exited successfully.

With Smart App Control enabled, initial launch attempts produced App Control
event `3077` for both artifacts. The policy was disabled during each authorized
Graybox test window and restored afterwards. A separate check after each run
confirmed `On`, enforced policy, and zero staging directories, test services,
and Event Log sources. [App Control event reference](https://learn.microsoft.com/en-us/windows/security/application-security/application-control/app-control-for-business/operations/event-id-explanations)

### OPC Foundation DA 2.05a fixture

The source-built fixture jobs rebuilt the adapter for each architecture and
completed the non-destructive suite with three controlled source outage and
recovery cycles and 200 soak Reads. The earlier fixture run for the initial
laptop revision is also available.
[Earlier 386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46173483247/job/141066908681),
[earlier amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46173483247/job/141066908963)

| Area | Observed on both architectures |
|---|---|
| HTTP and DA runtime | Root and nested Browse, ordered partial Device Read, default-disabled Write, strict typed Write, and source Write denial passed. The one-slot regression included both Read and same-value Write. The stability probe completed 5,000 sequential Reads and 3,200 mixed requests with overload recovery. |
| gRPC | Unary operations and typed notifications passed. On one client connection, the old stream ended explicitly during a DA outage, the refused Write was absent after recovery, explicit resubscription delivered, and cancellation returned the group count to zero. |
| OPC UA | Session and address-space operations, array Write refusal, changed and restored array notifications, and analog percent deadband passed. The Publish limit of one notification preserved pending delivery. DA outage handling discarded pending values and required explicit creation of monitored items before delivery resumed. |
| OPC UA advertised endpoint | Setup, `run --config`, and Windows Service installation refused four invalid advertised URLs. A valid URL preserved the hostname and escaped resource path in both discovery fields. [Detailed result](#opc-ua-advertised-endpoint-url-validation) |
| OPC UA Hello | An unrecognized path or query and a different scheme received `Bad_TcpEndpointUrlInvalid` followed by connection closure. The same resource opened a session and served a DA Read through the IPv4 host alias. [Detailed result](#opc-ua-hello-endpoint-resource-validation) |
| MCP stdio | All nine tools ran with explicit source selection. Both Write modes passed. The same session discarded the group invalidated by a DA outage, refused Write without replay, and delivered after explicit resubscription. |
| Array shapes | HTTP, gRPC, and MCP completed Read, Write, and restoration for `VT_I4` and `VT_BSTR` vectors and preserved two-dimensional `VT_I4` arrays with signed lower bounds. OPC UA delivered zero-based arrays and reported `Bad_NotSupported` for nonzero lower bounds. [Detailed result](#recorded-result-safearray-round-trips) |
| Optional DA interfaces | Known ItemID Read and typed Write passed with and without Browse and property interfaces, and with the callback connection point absent. The frontends reported the corresponding capability errors. [Detailed result](#recorded-result-optional-da-interfaces) |
| Setup and service | Registration-only detection, guided setup, and service-mode DA access under LocalService passed. Both setup and direct installation showed the native bind error for HTTP, gRPC, and OPC UA. Failed startup cleanup, same-config retry, duplicate refusal, and uninstall passed. [Detailed result](#windows-service-startup-rollback-and-retry) |
| Automatic port assignment | HTTP and gRPC guided setup and direct reinstall reported the current TCP port. A real DA Read succeeded through every printed address. [Detailed result](#windows-service-automatic-port-assignment) |

### Result limits and outstanding coverage

| Item | Recorded status |
|---|---|
| Graybox service-mode DA access | Temporary HTTP, gRPC, and OPC UA services passed lifecycle checks. The Graybox DA activation probe under the HTTP LocalService process returned `0x80070005`. |
| Graybox on amd64 | The amd64 adapter printed `--version`. DA calls to the x86 Graybox installation used the 386 adapter. |
| Disconnection and recovery | The laptop reported disconnected startup with an unregistered CLSID. The current controlled source outage and recovery cases ran on the fixture. |
| Frontend applicability | HTTP has no Subscribe endpoint. MCP uses stdio and excludes Windows Service mode. OPC UA uses `SecurityPolicy None`. |
| Local destructive review | Deferred. Its distinct release evidence is tracked in the [destructive review record](local-vm-destructive.md#execution-status). |

## Matrix

The matrix records only executed real local-COM results. Unit doubles,
cross-builds, and Windows ABI tests are not interoperability results.

| DA Server | Version | Windows | Server bitness | Adapter arch | Connect | Browse | Read | Write | Subscribe | Reconnect | Notes |
|---|---|---|---|---|---|---|---|---|---|---|---|
| OPC Foundation OPC Classic Core Components TestServer | source commit `efe0d1d1` | Server 2025 | x86 | 386 | PASS | PASS | PASS | PASS | PASS | PASS | DA 2.05a fixture; [HTTP/reconnect evidence](https://github.com/jiind/opcda-access-adapter/actions/runs/32632091320), [gRPC evidence](https://github.com/jiind/opcda-access-adapter/actions/runs/32752269529), [Subscribe evidence](https://github.com/jiind/opcda-access-adapter/actions/runs/32803232555) |
| OPC Foundation OPC Classic Core Components TestServer | source commit `efe0d1d1` | Server 2025 | x64 | amd64 | PASS | PASS | PASS | PASS | PASS | PASS | DA 2.05a fixture; [HTTP/reconnect evidence](https://github.com/jiind/opcda-access-adapter/actions/runs/32632091320), [gRPC evidence](https://github.com/jiind/opcda-access-adapter/actions/runs/32752269529), [Subscribe evidence](https://github.com/jiind/opcda-access-adapter/actions/runs/32803232555) |
| Graybox Software Gray Simulator | file `1.7.9.701`, product `1.7.0.0` | build 10.0.26200.9168 | x86 | 386 | PASS | PASS | PASS | PASS | PASS | PASS | One operator-supplied installation, manual run on 2026-09-16; provenance is not independently established; HTTP, gRPC unary/streaming, DA Subscribe core, and read-only OPC UA exercised |

## Recorded result: SAFEARRAY round trips

The Windows Server 2025 fixture run on 2026-11-28 tested adapter PR #241
head `bf594da88badfbd034cb6e18e53809b7e4c067a4` against the source-built
OPC Foundation DA 2.05a TestServer pinned at `efe0d1d1`. The staged fixture
added zero-based one-dimensional `VT_I4` and `VT_BSTR` arrays. The Windows
386 and amd64 jobs passed. The first amd64 attempt stopped at the HTTP
service Event Log check, before the array cases. The rerun passed that
check and the remaining suite. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46136776873/attempts/2)

| Frontend | Executed cases |
|---|---|
| HTTP | Device Read preserved actual and canonical VARTYPE, element type, bounds, dimensions, and order. Typed Write changed both arrays, and a second Read confirmed restoration. |
| gRPC | Typed device Read preserved actual and canonical VARTYPE, shape, and order. With Write enabled, typed Write changed both arrays and a second Read confirmed restoration. |
| MCP | Device Read and the initial DA notification preserved actual and canonical VARTYPE, shape, and order. Both groups were explicitly released. With Write enabled, typed Write changed both arrays and a second Read confirmed restoration. |
| OPC UA | Browse exposed both item NodeIDs. Read returned Int32 and String arrays with the expected element counts and order. Array Write returned `Bad_TypeMismatch` with Write enabled. |

String coverage included Unicode and an empty element during write round
trips. The probes recorded operation outcomes and metadata for the two
zero-based vectors.

PR #242 head `002c3e45b47c873f31c1017a9d99cc4e82869791` extended the fixture
probe to read the OPC UA attributes after reading the arrays. On 386 and
amd64, the Int32 and String nodes reported their element `DataType` and
`ValueRank` `0` (`OneOrMoreDimensions`). `Write` with either an array or a
matching scalar returned `Bad_TypeMismatch` for the known array node. The
386 job passed on rerun after its first attempt stopped at the HTTP service
Event Log check. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46137910254/attempts/2)

PR #245 head `9cd344271ae1d98135ba6a0717accb337d2e8836` passed on 386 and
amd64. gRPC Subscribe and the MCP subscription tools received the initial,
changed, and restored values for both fixture arrays with their VARTYPE,
shape, and element order intact. Each operation restored the original value
and released its DA group. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46139923388)

PR #246 head `e186d0032158f1a149f3d6a46cf9d50c95e2a742` passed on 386 and
amd64. An OPC UA MonitoredItem received the initial, changed, and restored
Int32 array through Publish with the expected UA element type, count, and
order. A separate loopback HTTP adapter wrote the changed array to the same
fixture, restored its original value, and was stopped after the OPC UA probe
deleted the subscription. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46140672437)

PR #247 head `114b68f014b18b405991ddc0fb26a477b2af215f` verified the
sample device's negative-bound behavior on 386 and amd64. HTTP Write sent
an Int32 array with lower bound −2 and length 3. The source recreated a
zero-based vector of length 1, and HTTP Read reported that shape and the
retained element. The test then restored and read the original array. The
sample device computes its vector length from the first upper bound plus
one. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46142125456), [pinned sample implementation](https://github.com/OPCF-Members/OPC-Classic-CoreComponents/blob/efe0d1d1ea86a8a727bf26a501a261765e836766/Source/Shared/OpcUtilityClasses/COpcVariant.cpp)

### Two-dimensional arrays and signed lower bounds

The 2026-11-29 KST Windows Server 2025 run tested PR #267 head
`86c61b4ae3c51567207c87eafd3e77f79837beca` on 386 and amd64. The pinned OPC
Foundation sample created two 2×3 `VT_I4` matrices in native OLE Automation
storage, with respective lower bounds `[0, 0]` and `[1, -2]`. The
fixture copies both native variants and compares their complete shape and
contents when sampling. The initial run passed the gRPC Reads and timed out
in a gRPC array subscription. The follow-up used the full-array comparison
and completed both jobs. [Initial run](https://github.com/jiind/opcda-access-adapter/actions/runs/46176359128), [passing run](https://github.com/jiind/opcda-access-adapter/actions/runs/46176751557), [Windows VariantCopy](https://learn.microsoft.com/en-us/windows/win32/api/oleauto/nf-oleauto-variantcopy)

| Frontend | Observed on both architectures |
|---|---|
| HTTP | Device Read preserved actual and canonical VARTYPE, both dimension lengths, signed lower bounds, and element order. Typed Write changed the final element and readback verified the change and restoration. The separate vector test still observed the sample device's original bound normalization. |
| gRPC | Typed Read preserved both matrix shapes. Subscribe delivered initial, changed, and restored samples with exact dimensions and ordered elements. Readback confirmed the typed Write and each stream released its DA group. |
| MCP | The independent stdio client verified the same shapes through Device Read, typed Write, and initial, changed, and restored subscription samples. It released the groups and exited cleanly. |
| OPC UA | Browse found both nodes. Attribute Reads returned Int32 and ValueRank `0`. The zero-based Read and Publish carried `ArrayDimensions` `[2, 3]` and ordered elements. The offset Read returned status-only `Bad_NotSupported`. Changing only one lower bound produced the same status in Publish, and restoring the original array resumed value delivery. Array Write returned `Bad_TypeMismatch`. |

## Recorded result: Optional DA interfaces

The 2026-11-29 KST Windows Server 2025 run tested PR #268 head
`49b4207b41de8252ebb376470df1017cb7f34290` on 386 and amd64 with the
source-built OPC Foundation fixture. One profile omitted
`IOPCBrowseServerAddressSpace` and `IOPCItemProperties`. The other retained
both interfaces and omitted the group's `IOPCDataCallback` connection point.
The fixture selected the profile for the lifetime of each server process.
The validation removed each profile file and completed the default suite.

| Frontend | Browse and properties absent | Callback connection point absent |
|---|---|---|
| HTTP | Status reported both capabilities as unsupported. Browse and both property endpoints returned HTTP 422 with `BROWSE_UNSUPPORTED` or `PROPERTIES_UNSUPPORTED`. The known `VT_R4` item supported Device Read and same-value Write. The unknown row preserved `0xC0040007`. | Status reported Subscribe as false. Browse, property discovery, property Read, Device Read and same-value typed Write passed. |
| gRPC | Browse and property calls returned `Unimplemented` with their capability codes. Direct Read, typed Write, and initial, changed and restored Subscribe samples passed. | Browse and properties passed. Subscribe returned `Unimplemented` with `SUBSCRIBE_UNSUPPORTED`. The same connection supported typed Write and readback. |
| OPC UA | Browsing the source folder and reading a known DA property's Value returned `Bad_ServiceUnsupported`. The item Browse had no property references. A known item NodeId supported Read and Write, and two MonitoredItems received initial, changed and restored values. | Browse and properties passed. CreateMonitoredItems returned `Bad_ServiceUnsupported` with no monitored item ID. Read, Write and readback passed in the same session. |
| MCP | Browse and both property tools returned their capability errors. Read and subscription setup worked with Write disabled. With Write enabled, change and restoration callbacks arrived. | Browse and properties passed. Subscribe returned `SUBSCRIBE_UNSUPPORTED`. Read worked in both Write modes and same-value Write read back in enabled mode. |

HTTP, gRPC and MCP retained their connection generation. The gRPC and MCP
checks confirmed zero active DA groups at the end of each profile. The
initial run passed HTTP and gRPC for the first profile and stopped during
OPC UA OpenSecureChannel because the probe supplied a different policy URI
from its configured listener. The passing run used the configured URI.
[Initial run](https://github.com/jiind/opcda-access-adapter/actions/runs/46177815839),
[passing run](https://github.com/jiind/opcda-access-adapter/actions/runs/46178104489)

## Recorded result: MCP stdio and OPC Foundation fixture

- Executed on 2026-10-27 for PR #227 head
  `c239c6d932b4a6a613a9def8fe00891938f20687` in
  [real-DA run 40433423781](https://github.com/jiind/opcda-access-adapter/actions/runs/40433423781).
  Both Windows Server 2025 jobs, 386 and amd64, passed and recorded
  `MCP_STDIO_PASS tools=9 source=explicit stdout=protocol-only valuesLogged=false realDA=true`.
- The source was the existing pinned OPC Foundation DA 2.05a fixture; no vendor
  binary was added. An independent Python standard-library client used actual
  stdin/stdout for MCP `2025-11-25` initialization, tool discovery, calls, and EOF.
- Separate processes checked default-disabled and explicitly enabled Write.
  Status preserved the selected CLSID and capabilities. Root/nested Browse and
  ordered Read of `Test/Int32` plus an invalid ItemID passed. The known item kept
  `VT_I4`, raw Quality `192`, and a source timestamp; the invalid item kept
  `0xC0040007`.
- Available Item Properties and property reads excluding value/Quality/time
  retained order. `VT_R8` Write to `Test/Float` returned `TYPE_MISMATCH`;
  one same-value `VT_R4` Write succeeded. No process values were printed or stored.
- A single-item DA group reported its revised rate and initial callback. After
  explicit release, the group count was 0. A second unreleased group remained
  when stdin EOF caused normal process exit. Go integration tests separately
  checked ownership, coalescing, invalidation/discard, cancellation, bounds,
  and cleanup calls.
- This MCP run did not establish change-driven callbacks, reconnect within an
  MCP session, real SAFEARRAY behavior, other vendors, or every MCP host.
  Do not conflate it with the separate DA core and gRPC results.

### MCP recovery within one stdio session

PR #253 head `511953968656f7b22d1f59fa5d8e3dcb3a892838` passed on Windows
Server 2025 with the pinned fixture on 386 and amd64. One Python MCP client
kept its session open across a controlled fixture outage and recovery.

- During the outage, device Read failed without a stale value. The old
  subscription returned `SUBSCRIPTION_INVALIDATED` and Write returned
  `RUNTIME_UNAVAILABLE`.
- Reconnect advanced the generation and reconnect count. Device Read resumed,
  the outage Write was absent, and the active group count remained zero.
- An explicit resubscribe returned a new handle and a successful callback from
  the new generation. The retired handle then returned `SUBSCRIPTION_NOT_FOUND`.
  Explicit unsubscribe returned the group count to zero. The client also
  verified normal adapter exit on stdin EOF. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46158978771)

## Recorded result: Graybox Gray Simulator

- Executed: 2026-09-16 on one local Windows build 10.0.26200.9168 host.
  Adapter head: `c6738571b5bce613c0d1579fb97f6bca23fc3892`; the 386
  validation binaries were built with Go 1.27.1. This was the operator-approved
  one-off manual run in ADR-0017 option C, not a new CI fixture.
- Server: machine-wide x86 registration `Graybox.Simulator.1`, CLSID
  `{2C2E36B7-FE45-4A29-BF89-9BFBA6A40857}`. File version `1.7.9.701`, product
  version `1.7.0.0`, SHA-256
  `D300C7BFE3B8F01A6ADDF08EC821D7626F75E792A7A50F6AF64CC35B030BC76B`.
  The installed binary was supplied by the operator; no first-party download,
  signature, or vendor checksum was available to establish its provenance, and
  neither the binary nor an installer entered this repository.
- Registration-only detection found that exact server in the 32-bit registry
  view and no `OPC_DA_20` server in the 64-bit view. The 386 adapter then
  connected through local COM at generation 1 and reported Browse, Read, Write,
  Subscribe, and Item Properties supported.
- A complete bounded Browse walk returned 15 branches and 146 leaves. Every
  branch supplied an ItemID and every leaf kept the exact ItemID returned by
  the source.
- One ordered Device Read covered 19 real items and one unknown ItemID. Graybox
  returned successful per-item HRESULT `0x00000001`, raw Quality `32`, no source
  timestamp, and access rights raw `1` or `3`. Successfully decoded source
  types included `VT_UI1`, `VT_UI2`, `VT_UI4`, `VT_UI8`, `VT_I2`, `VT_I4`,
  `VT_I8`, `VT_R4`, `VT_R8`, `VT_BOOL`, and `VT_BSTR`. `VT_DATE` was preserved
  as both actual and canonical type and failed explicitly as
  `UNSUPPORTED_VARTYPE`; it was not converted. The unknown ItemID remained in
  request order with `OPC_E_UNKNOWNITEMID` (`0xC0040007`).
- `IOPCItemProperties` offered identifiers 1 through 7 and 101 on the sampled
  writable numeric item. Values for 1, 5, 6, 7, and 101 preserved the source's
  VARTYPE and successful HRESULT; properties 2, 3, and 4 were deliberately not
  requested through the property-value endpoint.
- HTTP Write was first refused with `WRITE_DISABLED`. With Write explicitly
  enabled, a `VT_R4` request against a `VT_R8` item failed as
  `TYPE_MISMATCH`; one ordered batch then wrote and read back writable
  `VT_R8`, `VT_BOOL`, and `VT_BSTR` storage items and restored all three
  original values. A same-value `VT_R4` Write to a read-only item preserved
  `OPC_E_BADRIGHTS` (`0xC0040006`).
- One DA Subscription requested `250ms` and the source revised it to `250ms`.
  All three items arrived through real `IOPCDataCallback::OnDataChange`
  callbacks; three typed writes produced three change callbacks. Twenty-four
  subscribe/unsubscribe cycles exceeded the configured maximum concurrent
  subscription count without leaking a DA group, advise cookie, or identifier.
- The gRPC frontend separately preserved the same exact source CLSID,
  capabilities, six named root branches, nested ItemID, ordered partial Read,
  Item Properties, default-disabled Write, strict typed Write, source-denied
  Write, and restored three-type batch Write. Its server-streaming Subscribe
  reported the `250ms` revised rate, carried a change-driven callback, and
  released the DA group when the client ended the stream. On server termination
  the stream ended with `Aborted`, restored no subscription implicitly, and
  delivered again only after an explicit generation-2 resubscribe.
- Graybox's callback metadata varied without an adapter semantic change. Before
  the induced termination its initial callbacks reported raw Quality `216` and
  source timestamps present for all three sampled items. The initial callbacks
  after reconnect reported raw Quality `32` and timestamps absent. Device Read
  also reported Quality `32` and timestamps absent. Every form was carried
  exactly as supplied rather than normalised to one of the others.
- Terminating `gb_opcsim.exe` invalidated the active subscription and discarded
  its pending set. Reconnect advanced the connection generation from 1 to 2,
  restored zero subscriptions, rejected the old identifier, and delivered a
  new initial callback only after explicit resubscribe. The changed storage
  value was restored after reconnect.
- The read-only OPC UA frontend completed Hello/Acknowledge, SecureChannel,
  endpoint verification, session activation, Browse, Item Properties handling,
  and Read. It published all 15 branches and 146 leaves. The sampled source
  item produced `Bad_WaitingForInitialData` (`0x80320000`) from raw Quality 32
  with no synthesized source timestamp. The property walk reported two
  unnamed/unmapped properties and one item description, with no named Table A.1
  property variable (`tableA1=none`).
- A bounded soak completed 200 three-item Device Reads with zero errors in
  407ms. Observed deltas were adapter handles `+16`, adapter private bytes
  `+2,842,624`, server handles `0`, and server private bytes `+98,304`; the
  server process count stayed at one. Adapter logs contained listener lifecycle
  records only and no ItemID or process-value field.

This result establishes behavior for one installed x86 copy only. It does not
establish the binary's provenance, other Graybox versions, x64 behavior, broad
vendor compatibility, or OPC certification. The server exposed scalar items
only, so it added no real-source SAFEARRAY evidence.

## Graybox four-frontend validation on 2026-11-28

The Windows 10.0.26300.10075 laptop ran adapter commit
`d67bb6b29b282cc0d38bc1bdd03183a9816deb66`, built for `windows/386` with
Go 1.26.0. The executable SHA-256 was
`3302DFF53847CAD60EE51D76D42BAAAD872D5283D85474E65FDF8E9BD1DAFFFB`.
The operator supplied the Graybox installer. The installed x86 executable
matched the SHA-256 and file version `1.7.9.701` in the previous Graybox record.
The source was the exact local CLSID `{2C2E36B7-FE45-4A29-BF89-9BFBA6A40857}`.
The probes retained process values in memory during comparisons and recorded
operation results and metadata.

| Area | Observed result |
|---|---|
| HTTP/JSON | PASS for Status, full Browse, ordered Device Read, property enumeration and partial property Read, Write policy, strict typing, source access denial, changed-value Write and restoration, input rejection, backpressure and recovery. |
| gRPC | PASS for Status, root/nested Browse, ordered partial Device Read, item properties, default-disabled Write, strict typing, source access denial, typed Write, two change-driven updates, restoration, and cancellation cleanup. Twenty-four rapid subscribe/cancel cycles finished with zero active groups. During a source outage, Read returned `Unavailable` and the old stream ended with `Aborted`. Reconnect advanced the generation and delivered again after explicit resubscription. |
| OPC UA | PASS for UA-TCP, `SecurityPolicy None` endpoint, SecureChannel, session activation, full address-space Browse, BrowseNext and continuation-point release, property nodes, Bad Quality mapping, default-disabled Write, strict typing, read-only denial, changed-value Write, and source readback and restoration. A Subscription and MonitoredItem received two usable change-driven Publish notifications at a revised interval of 250 ms. Republish returned the same sequence, and acknowledgement removed it. Disabling publishing stopped notifications and reenabling delivered the newest value. DeleteMonitoredItems, DeleteSubscriptions, CloseSession and CloseSecureChannel succeeded. Unsupported services returned a ServiceFault and the channel continued serving. |
| MCP stdio | PASS for initialization, all nine tools, exact IDs, source metadata, property ordering and refusal, default-disabled Write, strict typing, Unicode `VT_BSTR` Write, latest-per-item delivery, restoration, explicit unsubscribe, stale-handle rejection, and EOF with a group still owned. The Windows process opened zero TCP listeners and stdout carried protocol messages. FAIL for rapid repeated subscribe/unsubscribe. |
| Guided setup | PASS for explicit source and all four frontend choices, save-only operation, default-disabled Write, exclusive configuration creation, and rejecting zero or two sources and multiple frontend settings. Detection and save-only setup left the Graybox PID set unchanged. |
| Windows Service | PASS for LocalService/automatic-start metadata, one configured loopback listener, lifecycle Event Log entry, and complete service and Event Log source removal for HTTP, gRPC and OPC UA. MCP service installation was refused. Graybox activation in the HTTP LocalService process was BLOCKED by `CoCreateInstance(IOPCServer)` with `0x80070005`. |

- HTTP Browse returned 15 branches and 146 leaves. Device Read succeeded for
  124 leaves across 12 VARTYPEs and explicitly refused 22 `VT_DATE` leaves.
  Successful rows had raw Quality `32`, absent source timestamps, and
  successful HRESULT `0x00000001`. An unknown ItemID preserved `0xC0040007`.
  Properties 1, 5, 6, 7 and 101 were queryable on the sampled storage item.
  An unknown property preserved `0xC0040203`, and a reserved property caused
  request rejection. The source-denied Write preserved `0xC0040006`.
- The HTTP stability probe completed 5,000 sequential Reads, 3,200 mixed
  requests across 16 workers, incomplete header and body cases, oversized and
  malformed requests, and a 48-request saturation case. With 32 request slots
  occupied, 16 overload requests returned `QUEUE_FULL` and the listener
  recovered. A separate 1,000-iteration, three-item Read soak took 2,571 ms.
  Adapter private bytes grew by 5,726,208 and handles by 16. Sampled Graybox
  private bytes grew by 348,160 and handles by zero, with a stable PID set over
  that interval.
- Three HTTP source-stop cycles returned unavailable Read without cached data
  and preserved HRESULT `0x800706BA`. The connection advanced from generation
  1 to 4. After each recovery, Read lazily registered the items again and the
  Write rejected during the outage did not appear in the storage item.
- OPC UA mapped Graybox raw Quality `32` to `Bad_WaitingForInitialData`
  (`0x80320000`) with absent source timestamp and value. A separate read-only
  HTTP process verified the two changed `VT_R8` values and the restoration.
  The source exposed unnamed properties and item descriptions. It exposed no
  named Table A.1 property, so this run could not validate named mapping or the
  acceptance of a UA percent deadband on an item with `EURange`.
- Two diagnostic MCP runs completed three rapid cycles and stopped on the
  fourth. The adapter exited with code 2 and reported
  `runtime.Pinner: found leaking pinned pointer; forgot to call Unpin()?`.
  The DA COM teardown removes the callback's registry entry and only unpins
  when its reference count has dropped to the adapter's own reference. A
  delayed COM release is consistent with the observed unrooted pin owner.

Graybox provides x86 registration and scalar items in this installation.
The separate [OPC Foundation fixture run for PR #237](https://github.com/jiind/opcda-access-adapter/actions/runs/45027358487)
passed its x86 and x64 jobs. The [dedicated Windows VM destructive review](local-vm-destructive.md)
remains open, including machine permission mutation and reboot. The array
result uses the [separate OPC Foundation fixture](#recorded-result-safearray-round-trips).

### Follow-up: delayed callback release and LocalService

- The callback-lifetime regression passed on the same Windows laptop for
  both `386` and `amd64` test binaries. It holds a server reference through
  teardown and forced Go collection, verifies that a late notification cannot
  reach the retired subscription, and confirms the last COM reference
  releases the pin. This was a native test with a simulated callback.
- Windows application control refused to launch earlier builds of the fixed
  `386` adapter with `WinError 4551`.
- The read-only COM inventory matched the installed Graybox CLSID and AppID.
  The AppID had no `LaunchPermission`, `AccessPermission`, or `RunAs`
  override in either registry view. The System log contained matching
  DistributedCOM `10016` events. The earlier LocalService activation result
  remains **BLOCKED**; no COM configuration changes were made.

### Follow-up: Graybox rerun and startup diagnostics

The same Windows laptop ran adapter commit
`a04bea73c3362c699813eb0b12fe5af8648656f3`, built for `windows/386` with
Go 1.26.0. The executable SHA-256 was
`cdfcaad510c29b7d8aafc27fa692f5f8651680cdf4577ad94aa38502437c1adf`.

- Foreground HTTP reported listener startup and a successful Graybox DA
  connection in separate messages. A second run configured an unregistered
  CLSID and kept its listener available. It reported
  `CoCreateInstance(IOPCServer)` with `0x80040154` once across repeated
  connection attempts.
- The MCP client completed 100 rapid subscribe/unsubscribe cycles with Write
  disabled and 100 with Write enabled. Both runs reached zero active groups,
  handled stdin EOF with an owned group, and exited normally. The enabled
  run also received change-driven `VT_BSTR` notifications, verified
  latest-per-item delivery, and restored the test item. The probe recorded
  counts and operation outcomes.
- The executable's help and the Windows configuration-output regressions
  passed on the laptop. The [Windows fixture workflow](https://github.com/jiind/opcda-access-adapter/actions/runs/46130629647)
  verified separate listener-started and source-connected Application Event
  Log records for HTTP and gRPC services on `386` and `amd64`.

A later non-destructive pass reused the same verified binary. HTTP, gRPC,
OPC UA, and MCP passed their foreground scenarios. HTTP browsed 146 leaves;
124 device Reads succeeded and 22 `VT_DATE` items returned
`UNSUPPORTED_VARTYPE`. The gRPC stream delivered change notifications. OPC UA
verified BrowseNext, Write, Publish, Republish, and acknowledgement. MCP ran
32 rapid group cycles with Write disabled and 32 with Write enabled; the
enabled run restored its test item. Setup preserved existing configuration
files and left the Graybox process set unchanged. Temporary HTTP, gRPC, and
OPC UA services installed and uninstalled successfully. The HTTP Graybox
connection under LocalService remained blocked, and its Event Log contained
one source warning with `0x80070005`.

A subsequent read-only HTTP smoke attempt used adapter commit
`4a7b9af71f0d147fd0e32148dbaf3213ba321955` built for `windows/386` with Go
1.26.0. The transferred executable's SHA-256 matched
`79b076e18f0d96657e259ea74176777e7f115eccf567c9b27724f00969b2b3f1`.
Windows denied launch and recorded App Control event `3077` for the artifact.
The attempt ended before DA activation and removed the temporary test files.
[Windows App Control event IDs](https://learn.microsoft.com/en-us/windows/security/application-security/application-control/app-control-for-business/operations/event-id-explanations)

On 2026-11-29 KST, the laptop received a Windows 386 build of
`2b602343192517918ac54c5c63194987c7f1aa19`. The transferred executable matched
SHA-256 `c71d727637a2215f6aeeba336ee6d4601f3b4d5cf9a8da084be3e1172fc3f04b`.
Windows denied the `--version` launch and recorded App Control event `3077`
for that artifact. The temporary executable and staging folder were removed.

### Follow-up: rerun with Smart App Control temporarily disabled

On 2026-11-29 KST, the same laptop reran both previously blocked artifacts
after verifying their recorded SHA-256 hashes. `2b602343192517918ac54c5c63194987c7f1aa19`
completed `--version`. `4a7b9af71f0d147fd0e32148dbaf3213ba321955` connected to
the selected Graybox CLSID over local COM and passed HTTP Browse, valid and
invalid Device Read, default-disabled Write, and the single loopback listener
check.

The laptop also tested `main` commit `fd1eeedd8338978dbef9b9ccac602c6c993c0a5e`,
built with Go 1.26.0. The Windows 386 artifact's SHA-256 was
`9ded71e4c2123b2950e6e0d8e66c0ee9bbf8eff3660a23940248404262d08585`.
Both 386 and amd64 completed `--version`. Graybox scenarios used the 386 build.

| Area | Observed result |
|---|---|
| HTTP | Browsed 15 branches and 146 leaves. Device Read succeeded for 124 leaves and returned `UNSUPPORTED_VARTYPE` for 22 `VT_DATE` leaves. Ordered partial Read preserved `0xC0040007`. Default-disabled Write, strict type refusal, and same-value `VT_BOOL` Write with readback passed. |
| gRPC | Exact source status, root and nested Browse, ordered partial Read, item properties, default-disabled Write, strict typing, source denial, and change-driven Subscribe passed. Both changes arrived, the storage value was restored and read back, and 24 subscribe/cancel cycles ended with zero active groups. |
| OPC UA | Endpoint and session, Browse and BrowseNext release, property nodes, Read, default-disabled and strict typed Write, read-only denial, change-driven Publish, Republish and acknowledgement, publishing disable and resume, monitored-item deletion, and session and channel close passed. The changed storage value was restored and read back. |
| MCP stdio | All nine tools, exact IDs, property reads, startup diagnostics, 32 group cycles in each Write mode, latest-per-item delivery, `VT_BSTR` restoration, and EOF passed. The process opened zero TCP listeners. |
| Configuration and services | UTF-8 BOM loading, duplicate field refusal, saved configuration protection and frontend selection passed. Temporary HTTP, gRPC and OPC UA services installed as LocalService, stopped, restarted their configured loopback listener, and uninstalled. MCP service installation was refused. HTTP service activation of Graybox returned `CoCreateInstance(IOPCServer)` with `0x80070005`. |

The first network runner lost the probe exit codes. The corrected runner
repeated the gRPC and OPC UA cases with successful exit codes. Smart App
Control was disabled during each test run and restored afterwards. A separate
read confirmed the enforced `VerifiedAndReputableDesktop` policy and zero
remaining staging directories, test services, and Event Log sources.

## Recorded result: OPC Foundation DA 2.05a fixture

- Executed: 2026-08-23 on ephemeral GitHub-hosted Windows Server 2025 VMs.
- Adapter head: `5267aec6e05f98dff5da4721ded6315e5a2ba990`; tested pull-request
  merge tree: `a97fc2d58bdfb4e1470e2f869d3dfbbf6681b61d`.
- Server source: `OPCF-Members/OPC-Classic-CoreComponents` at pinned commit
  `efe0d1d1ea86a8a727bf26a501a261765e836766`.
- Security boundary: source and built outputs both passed Microsoft Defender
  custom scans. The source/build audit and the limits of this evidence are in
  ADR-0006; antivirus and static review do not prove arbitrary code harmless.
- Both architectures connected through local COM, detected Browse, returned
  the exact nested ItemIDs, preserved partial Read ordering, rejected Write by
  default, enforced a strict type mismatch, completed an explicitly enabled
  typed value Write, and preserved a source-denied Write result.
- The recorded Read metadata on both architectures was actual/canonical
  `VT_I4`, raw Quality `192` (`0x00C0`), source timestamp present, successful
  item HRESULT `0x00000000`, and invalid-ItemID HRESULT `0xC0040007`
  (`OPC_E_UNKNOWNITEMID`). The read/write item exposed canonical `VT_R4` and
  access rights raw `3`; the read-only item exposed canonical `VT_BSTR`, access
  rights raw `1`, and `OPC_E_BADRIGHTS` (`0xC0040006`) on Write.
- During a real server stop/unregistration the adapter returned no successful
  stale value, exposed disconnected/reconnecting state, advanced reconnect
  count and connection generation after re-registration, and lazy-registered
  the known ItemID again.
- Each architecture completed 200 bounded device Reads. Observed resource
  deltas were: 386 adapter handles `+8`, private bytes `+1,835,008`, server
  handles `0`, server private bytes `0`; amd64 adapter handles `+8`, private
  bytes `+1,978,368`, server handles `0`, server private bytes `0`.
- Fixture executable SHA-256 for run `32628886186`: x86
  `35B18E2542131907A256929FE1C5A54B204CAB8421AA9F90305E6C8B6583F681`;
  x64 `C715BFA24DE1414D6CC1E8A6B5F61FEE42530EB43A619BC6BD5185A7B0F6DDF7`.

### Phase 7 DA Subscribe core result

PR #31 workflow run
[`32803232555`](https://github.com/jiind/opcda-access-adapter/actions/runs/32803232555)
tested adapter head `a287b215960a251ececa5003480d027cff9f6210` on both native
x86/386 and x64/amd64. No frontend exposes Subscribe, so the probe drove the DA
runtime directly. Each architecture passed:

- one DA group per subscription with all three fixture items activated, and the
  server's requested rate of `250ms` revised to `300ms` and reported unchanged;
- a real `IOPCDataCallback::OnDataChange` snapshot delivered into the Go
  callback vtable for `Test/Int32`, `Test/Float`, and `Test/String`, each entry
  preserving its exact ItemID, VARTYPE, canonical type, access rights, raw
  Quality, timestamp presence, and HRESULT;
- three change-driven notifications: the fixture's `Test` items are static, so
  the probe wrote distinct `VT_R4` values to `Test/Float` through the ordinary
  typed Write path and the source reported every change;
- the coalescing bound, with no drained batch exceeding the subscription's
  active item count;
- 24 subscribe/unsubscribe cycles against a `MaxSubscriptions` limit of 16 with
  no leaked DA group or advise cookie, and no reused identifier;
- invalidation across an induced fixture termination, with pending values
  discarded rather than delivered, nothing restored implicitly by reconnect,
  the previous identifier unknown afterwards, and an explicit resubscribe
  receiving a new generation-scoped identity that delivered again
  (`sub-1-26` generation 1 to `sub-2-1` generation 2 on x64);
- no process value written to any probe output.

This is fixture evidence for the OPC Foundation DA 2.05a test server, not a
broad vendor-compatibility claim. ADR-0017 subsequently chose one manual run of
an operator-supplied Graybox installation; that separate result is recorded
above and does not broaden either server's evidence to other vendors or
versions.

PR #252 head `2ebf9bf70a9bdcfe85eee00e1bdf3763a65f7917` ran 24 Subscribe
deadline trials per architecture with the pinned fixture on Windows Server
2025. On 386, 12 requests returned `RUNTIME_DEADLINE` and 12 handed their
group to the caller. On amd64 the counts were 8 and 16. The probe explicitly
released accepted groups and used a successful device Read after each trial
to wait for the DA thread before checking that zero groups remained active.
[Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46158056233)

PR #256 head `9e6972f6f380c3e00088ceac3fedbefc122680a6` passed on Windows
Server 2025 with the pinned fixture on 386 and amd64. After reconnect to
generation 2, the DA runtime returned `SUBSCRIPTION_INVALIDATED` for a group
replacement requiring generation 1 and kept zero active groups. An explicit
Subscribe then created `sub-2-1` and received callbacks on both architectures.
[Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46161628899)

### Phase 8 OPC UA frontend result

PR #51 workflow run
[`32921155696`](https://github.com/jiind/opcda-access-adapter/actions/runs/32921155696)
tested adapter head `cc228a16f1b154b2c1e109f5a52161b7db32f7c6` on both native x86/386 and
x64/amd64. Each architecture passed, against the source-built OPC Foundation DA
2.05a fixture:

- the UA-TCP connection sequence, with 65536 byte buffers negotiated;
- an `OpenSecureChannel` issuing a channel and a token with a 60000 ms revised
  lifetime;
- `GetEndpoints` publishing exactly the configured endpoint URL and security
  policy URI, with security mode None, **no certificate**, and security level 0;
- `CreateSession` and `ActivateSession` with an anonymous identity;
- a Browse walk from Root through Objects to the source folder and down to the
  fixture's three DA items, with the address space filled from DA Browse on
  demand;
- a Read of one item returning `Good` with the source timestamp present;
- exactly one loopback TCP listener, Write disabled, and no process value in any
  log.

The security policy and transport profile URIs used in this run are
placeholders. The known URIs are published in the OPC Foundation profile
database, which OPC 10000-7 clause 1 points to rather than listing, so nothing
pinned here could check them and the run asserts only that the server publishes
exactly what it was configured with. **No third-party OPC UA client was involved**: the probe
uses this project's own codec, so this is evidence that the server is internally
consistent and reaches the DA source, not that a real UA client interoperates
with it. No conformance or interoperability claim is made.

### OPC UA advertised endpoint URL validation

On 2026-11-29 KST, PR #272 head
`b6f7dbdf37f526f71302e80df8a828217d858699` passed on Windows Server 2025
with the OPC Foundation DA 2.05a fixture on 386 and amd64.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46182208159/job/141094069634),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46182208159/job/141094069870)

Each architecture ran the following cases through guided setup, foreground
`run --config`, and `service install`.

| Advertised URL | Observed diagnostic |
|---|---|
| `opc.tcp://127.0.0.1:0/source` | The advertised port must be between 1 and 65535. |
| `opc.tcp:///source` | The endpoint URL requires a host. |
| `https://127.0.0.1:4840/source` | The endpoint must use `opc.tcp`. |
| `opc.tcp://0.0.0.0:4840/source` | The endpoint URL requires a concrete host address. |

All 24 attempts failed with the expected diagnostic. Guided setup exited
with code `2` and produced no configuration file. Foreground and service
installation exited with code `1` for the saved invalid files. No attempted
service or Event Log source remained.

The successful OPC UA service bound to the IPv4 loopback address and
advertised `localhost` with the resource path `/fixture/source%20line`.
The file and both fields in the GetEndpoints response preserved the exact
URL. The probe opened a session and read real DA fixture items.
Both jobs reported `OPCUA_ADVERTISED_ENDPOINT_REFUSAL_PASS` and
`OPCUA_SERVICE_ADVERTISED_ENDPOINT_PASS`.

### OPC UA namespace URI validation

On 2026-11-29 KST, PR #283 head
`9551722fafd0c0579da55bdd65f248b0d3b541d6` ran as PR merge
`6f917248a165d05ab32b5824698a784a8a410609` on Windows Server 2025 with
the OPC Foundation DA 2.05a fixture pinned at `efe0d1d1`.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46206391892/job/141169956640),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46206391892/job/141169956917)

Each job verified a saved OPC UA configuration with distinct URIs by running
it as a Windows Service and completing a fixture Read. Guided setup, saved
foreground run, and service installation then each refused the same three
namespace collisions. The cases covered equal application and source URIs,
an application URI matching the standard namespace, and a source URI
matching the standard namespace. All 18 refusals produced the expected
diagnostic. Guided setup left no file and service installation left no
registered service. Both jobs emitted `OPCUA_NAMESPACE_URI_REFUSAL_PASS`.

In a separate local check using the scripted DA source, asyncua resolved a
duplicate application and source URI to index 1 and received
`Bad_NodeIdUnknown` for the item. Addressing the same item at index 2 returned
`Good`. The adapter serves DA items at index 2 and reserves indices 0 and 1
for the OPC UA standard and application namespaces.
[OPC UA namespace table](https://reference.opcfoundation.org/specs/OPC-10000-5/6.3.1)

### OPC UA Hello endpoint resource validation

On 2026-11-29 KST, PR #273 head
`806cdef60cd3cf86df1512d5202b04cdc358b312` passed with the OPC Foundation
DA 2.05a fixture on Windows Server 2025, on both 386 and amd64.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46183191221/job/141097183252),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46183191221/job/141097183164)

The OPC UA service bound to IPv4 loopback and advertised `localhost` with
`/fixture/source%20line?view=fixture`. The probe opened three connections
that changed the path, query, or scheme in Hello. Each received
`Bad_TcpEndpointUrlInvalid` and EOF.

The next connection named the same resource with `127.0.0.1` in Hello. It
received ACK, kept the configured URL in the discovery response, opened and
activated a session, and read eight DA fixture items. Both jobs emitted
`OPCUA_HELLO_RESOURCE_PASS`. Local tests also covered both root forms,
case-sensitive paths, and percent-encoded delimiters.

### OPC UA session response body limit

On 2026-11-29 KST, PR #274 head
`9a54f2cfe0e5ca89c1f993bc5592c203ec8a11ce` passed on Windows Server 2025
with the OPC Foundation DA 2.05a fixture on 386 and amd64.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46184731686/job/141101970919),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46184731686/job/141101970715)

| Service request | Observed result on both architectures |
|---|---|
| Eight `CreateSession` requests limited to 128 bytes | Each returned `Bad_ResponseTooLarge` as a ServiceFault and echoed the request handle. The same SecureChannel then created and activated a session limited to 1,024 bytes. |
| Device Read of 100 `Test/Int32` entries on the bounded session | `Bad_ResponseTooLarge` ServiceFault with the original handle. |
| Device Read of one `Test/Int32` entry on the same session | One `Good` timestamped `Int32` result. |
| Device Read of 100 entries on the session with no body limit, on the same SecureChannel | All 100 `Good` timestamped `Int32` results. |

Both jobs emitted `OPCUA_SESSION_RESPONSE_LIMIT_PASS` with
`valuesLogged=false` and ended with `destructive=False`. The Go regression
tests also verified the exact byte boundary, reactivation on a fresh
SecureChannel, continuation point rollback for Browse and BrowseNext,
Write and monitor creation refusal before a DA call, and Publish and
Republish faults followed by another successful Publish. The Browse
regression gave successive requests the same clock tick to verify that an
older point is still eligible for replacement.

### OPC UA transport reactivation with a live DA source

On 2026-11-29 KST, PR #277 head
`3da2ddb22de5ece3fef31c2c1c5538cb39373124` ran as PR merge
`9fac07d38e8c867d2a92b53f1535e0e2f080ce95` on Windows Server 2025. The
OPC Foundation DA 2.05a fixture was pinned at `efe0d1d1`.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46203828768/job/141161810894),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46203828768/job/141161810719)

| Check | Result on both architectures |
|---|---|
| OPC UA transport | A fresh SecureChannel accepted explicit reactivation of the existing session after the original TCP connection closed. The DA source remained connected. |
| Unacknowledged notification | Republish on the same subscription returned sequence 1 with the original client handle, data value, status, and timestamps. |
| Pending notification | The next Publish returned sequence 2 on the original subscription for the other monitored item. |
| Cleanup | DeleteSubscriptions succeeded on the fresh channel. The probe logged status and identifiers only. |

Both jobs emitted `OPCUA_REAL_DA_TRANSPORT_REACTIVATION_PASS`. The
probe exercised explicit client reactivation.
[OPC UA Part 4, 6.7](https://reference.opcfoundation.org/specs/OPC-10000-4/6.7)

A separate local check used asyncua 2.0.1, Python 3.15.2, and the scripted DA
source on macOS arm64 at adapter revision
`de800fd93af40a5c4a4a821706c0d087ac76fb93`. All four runs automatically
reactivated the same session and recreated the subscription. A Read and a
new change notification succeeded after each reconnect.
[asyncua release](https://github.com/FreeOpcUa/opcua-asyncio/releases/tag/v2.0.1)

### asyncua automatic reactivation with a live DA source

On 2026-11-29 KST, PR #282 head
`5558db4876861cdc28095a51849355b62c480b4c` ran as PR merge
`69dfc5cda95987bd9ae706ea63710c0b37d1148f` on Windows Server 2025 with
the OPC Foundation DA 2.05a fixture pinned at `efe0d1d1`. Both architectures
used asyncua 2.0.1 and Python 3.12.10.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46205654549/job/141167618069),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46205654549/job/141167618299)

The client closed its own test socket while the DA source stayed connected.
In each run asyncua opened a new connection, reactivated the same session,
and created a new subscription with the same monitored DA item. Reads and
notifications carried a Good `Float` with a source timestamp. An explicit
test Write and its restoration each appeared in the new subscription, and
the final Read matched the original value. DeleteSubscriptions returned
`Bad_SubscriptionIdInvalid` for the now absent original subscription and
`Good` for the new one. Both jobs emitted `OPCUA_ASYNCUA_RECONNECT_PASS`
with status and version information only.

### OPC UA Browse refresh and item access rights

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64 exercised
the UA frontend against the scripted DA source. The test harness shortened
its Browse refresh interval to 50 ms. Each of three comparisons started with
a Device Read that reported the item's read-only rights. Before the fix, a
subsequent Browse without access metadata changed `AccessLevel` and
`UserAccessLevel` from `1` to `3`. After the fix, both attributes stayed at
`1` through the refresh.

The Go regression tests model DA reconnection with changed rights. They
verify that a fresh Write reaches the new connection, a later Read learns
the new source rights, and delayed metadata from an earlier connection
leaves the current rights intact. Explicit monitored item creation uses
the new connection and receives its notification after the earlier rights
had denied monitoring.

Three additional asyncua comparisons configured an eight-node budget and
populated eight distinct root branches. The second Browse previously returned
`Bad_TooManyOperations`. With the fix it returned `Good` with the same NodeIDs
in each run. The Go tests also verify that two concurrent branches share the
remaining node budget and that a refused branch retains its previous contents.

### OPC UA Browse and property refresh

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64 exercised
a scripted DA source with a one-second refresh interval. The harness offered
`EURange` and Scan Rate for a Float item. Three before-and-after comparisons
confirmed that the corrected parent Browse reported `AnalogItemType` after
discovery and kept the child branch's items through a root refresh. The
item's `EURange` and `MinimumSamplingInterval` remained visible through its own
parent's refresh. The procedures recorded statuses and metadata only.

Go regressions also cover independent branch and property cache keys, a
replacement branch ItemID, and discarding results when the DA connection
changes. A new connection uses its own property inventory for scan rate and
percent deadband decisions.

The PR #286 Windows fixture also passed the existing analog scenario on 386
and amd64. It discovered `EURange`, suppressed a change below the configured
deadband, delivered a change above it, restored the fixture value, and released
the monitored item and subscription.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46208638783/job/141177061027),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46208638783/job/141177060763)

### OPC UA shared Browse and property discovery

On 2026-11-29 KST, two asyncua 2.0.1 sessions using Python 3.15.2 on macOS
arm64 issued simultaneous Browse requests against a scripted DA source. The
source returned `REQUEST_LIMIT_EXCEEDED` during branch lookup and again in a
separate item property lookup. In each of three comparisons the earlier
adapter returned `Bad_TooManyOperations` to one session and `Bad_NotConnected`
to the other. The corrected adapter returned `Bad_TooManyOperations` to both
sessions for both operations. The probe printed status names only.

The Go regression verifies one source call per pair, preservation of the
underlying adapter error, independent cancellation of a waiting request, and a
successful new attempt after refusal.

### OPC UA removed and reintroduced Browse branches

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64 browsed a
scripted DA source with a one-second refresh interval. The source exposed
a branch, omitted it on the next root Browse, and returned it again with
the same DA ItemID and different children. In each of three comparisons,
the earlier revision `545cb81` returned `Good` for both Browse and a Read of
`NodeClass` on the removed folder. The corrected adapter returned
`Bad_NodeIdUnknown` for both. A direct Read of the known DA item returned
a Good Float while the folder was absent. When the folder reappeared, the
client saw its previous NodeID and the current children. The probe
recorded statuses and metadata only.

Go regressions check descendant and inverse-reference removal, preservation
of a shared item's surviving reference, and reuse of retired folder slots
after reconnect. A replacement that exceeds the node budget leaves the
old branch intact. A delayed DA Browse cannot populate a new presence of
the same folder. All three regressions passed 100 repetitions under the
race detector.

### OPC UA retry after property value lookup failure

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
browsed an item on a scripted source whose first Scan Rate lookup failed
with a DA runtime deadline. Across three comparisons, revision `9eac986`
returned `Good` for Browse and cached the failed discovery. The corrected
adapter returned `Bad_Timeout`. An immediate retry returned `Good` and
the client's Read of `MinimumSamplingInterval` matched the supplied
Scan Rate. The probe recorded only statuses and metadata.

The Go regression matched the Browse statuses for disconnection, deadline
and queue saturation. Each case made a fresh lookup on retry and retained
the successful Scan Rate result alongside a per-property failure for EU
Type. The regression passed 100 repetitions under the race detector.

### OPC UA vendor property refresh and retirement

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
browsed a scripted source with a one-second refresh interval. The source
changed a vendor property's description and its VARTYPE from `VT_I4`
to `VT_R4`, then removed that PropertyID from the inventory. Across three
comparisons, the earlier adapter kept the old BrowseName and Int32 DataType
and returned `Good` for Browse and NodeClass Read after removal. The
corrected adapter kept the same NodeID with the current name and Float
DataType, then returned `Bad_NodeIdUnknown` for both operations after removal.

The Go regressions verify reuse of retired property slots after a reconnect.
They also verify that a refused replacement leaves the previous inventory
intact with no partial attachment. Both passed 100 repetitions under the
race detector.

### OPC UA property Write after a DA connection change

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
used an in-memory DA fixture with Write explicitly enabled. The next
connection exposed a different DA ItemID for the same PropertyID. In
three comparisons, the earlier adapter accepted a Write through the cached
property and changed the previous item. The corrected adapter returned
`Bad_NotConnected` and preserved that item. A Browse of the owning item
then discovered the current mapping, and a new typed Write changed the
current target. The probe restored the fixture values and recorded statuses
and confirmation flags only.

The OPC UA regression passed 100 repetitions under the race detector. A
Windows unit regression checks that a stale request row is refused before
DA registration while the current rows reach canonical type validation.

### DA property calls during disconnect

The Windows unit regressions use the native session's disconnect transition
to check QueryAvailableProperties, GetItemProperties, and LookupItemIDs.
All three report `RUNTIME_UNAVAILABLE` once the session disconnects.
The same calls report `PROPERTIES_UNSUPPORTED` when the source capability
explicitly records an absent `IOPCItemProperties` interface.

### OPC UA source folder identity

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
tested a scripted DA source with two configured source folder names,
one matching a branch NodeID and one matching an item NodeID. In three
comparisons for each name, the earlier adapter reused the same NodeID for
the folder and the DA node. The corrected adapter supplied distinct NodeIDs
and the configured folder BrowseName. The client reached the nested branch,
read a Float from the source item, and read `Object` as the folder's NodeClass.

The Go regressions verify exact ItemID resolution, nested branch discovery,
both kinds of property identifiers, and the string NodeID used for an
ordinary source folder name. All passed 100 repetitions under the race detector.

### OPC UA branch identifier encoding

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
browsed a scripted DA hierarchy with named branches and a ten-level path.
In three comparisons, revision `e22ae32` published Unicode control
characters in branch NodeIDs and exceeded the UA length limit for deep
branches. The corrected adapter published control-free branch NodeIDs of
at most 4,096 characters and delivered the exact named-branch ItemIDs in
those NodeIDs. The client followed the deep path, browsed through an
earlier branch NodeID, and read a Float through the nested hierarchy.
The probe printed flags and statuses.

The Go regressions cover exact path segments and ItemIDs, long identifiers,
and retirement of an earlier identifier when a branch's ItemID changes.
All three passed 100 repetitions under the race detector.
[OPC UA Part 3 §8.2.4](https://reference.opcfoundation.org/specs/OPC-10000-3/8.2.4)

### OPC UA property identifier encoding

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
compared standard and vendor properties of two items on a scripted source.
The earlier adapter published Unicode control characters in both kinds
of property NodeID and exceeded 4,096 characters for the long ItemID.
In three comparisons, the corrected adapter published bounded NodeIDs,
read `EURange` and the vendor property from their exact DA owners, and
accepted an earlier direct Read identifier before property discovery.
The probe printed confirmation flags.

Two Go regressions passed 100 repetitions under the race detector. They
also verify that a typed Write to a property with a separate DA ItemID
uses that ItemID while property Read uses the owner.

The Windows jobs linked in the execution record checked that all properties
of the fixture's analog item published bounded string NodeIDs. Reading the
NodeId attribute through the earlier `EURange` identifier returned the new
published identifier on both architectures.

### OPC UA item identifier encoding

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
compared two items on a scripted DA source. One ItemID contained a Unicode
control character and the other exceeded the UA NodeID limit. In three
comparisons, the corrected adapter read both by their exact DA ItemIDs
before Browse, published identifiers within the string bounds, and reused
the same variables for Browse and subsequent typed Read. Three branch
and three property comparisons also passed with the combined changes.

The Go tests checked direct lookup, node reuse, property discovery, source
folder identity, and rejection of stale access rights after DA reconnect.
The two identifier tests and the existing access-rights test passed
100 repetitions under the race detector.

### OPC UA BrowseName before source discovery

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
read two known items before browsing them on a scripted DA source. At
revision `b27117c`, one initial BrowseName contained a Unicode control
character and the other exceeded 512 characters. All three comparisons
found both names within the QualifiedName bounds after the correction.
The test also verified exact initial DisplayName text, typed Read and
the same NodeID with the DA-supplied name after Browse.

A Go regression covered both Unicode control sets, 512 and 513 Unicode
characters, exact DA ItemID lookup, and the source name after Browse. It
and the existing item-identity tests passed 100 race-detector repetitions.
[OPC UA Part 3 §8.3](https://reference.opcfoundation.org/specs/OPC-10000-3/8.3)

### OPC UA vendor property BrowseNames

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
browsed ten vendor properties of one item on a scripted DA source. The
earlier adapter published collisions between source and generated names,
names outside the QualifiedName bounds, and modified display descriptions.
In all three comparisons the corrected adapter published unique bounded
names, kept the supplied display descriptions, and returned ten typed
property Reads for the original owner and PropertyIDs. Standard and vendor
properties named `EURange` were distinct in their respective namespaces.

Three Go property-name tests passed 100 race-detector repetitions. They
also checked the names after reordering the source inventory and adding a
repeated PropertyID.
[OPC UA Part 3 §4.5.2](https://reference.opcfoundation.org/specs/OPC-10000-3/4.5.2)

The two Windows jobs for PR #298 linked in the execution record checked every
published property of the real DA analog test item. Each BrowseName fit the
QualifiedName bounds and was unique on its owner. Both jobs reported
`propertyNames=true` with the analog deadband result.

### OPC UA configured source folder BrowseName

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
tested five configured labels on a scripted DA source in each of three
comparisons. Ordinary text and a 512-character Unicode label appeared
exactly. A 513-character label, a control character, and a label longer
than the NodeID bound used `Source` for BrowseName after the correction.
Browse and Read agreed on each label. The folder retained the exact
configured DisplayName and the same NodeID, and Browse on that NodeID
returned the DA hierarchy.

Five Go tests covering source folder naming and NodeIDs passed 100
race-detector repetitions, including both Unicode control sets.

### OPC UA BrowseNames from DA discovery

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
browsed a scripted DA source with control characters in a branch name
and item names of 512 and 513 Unicode characters. The earlier revision
emitted the raw control characters and the oversized BrowseName. In three
comparisons the corrected revision qualified the encoded branch and long
item names in the local server namespace. The branch whose literal DA name
matched the escaped text remained distinct in the source namespace.
The client followed both branches by the same NodeIDs, read all of the
fixture items, and compared Browse with Read for both name attributes.
DisplayName and the legal DA BrowseNames matched the source text.

Three Go tests passed 100 race-detector repetitions. The new regression
also checked the exact path and ItemID received by the DA runtime.
[OPC UA Part 3 §8.3](https://reference.opcfoundation.org/specs/OPC-10000-3/8.3)

Both Windows jobs for PR #300 verified the BrowseName bounds of the three
named branches and eight leaves of the pinned OPC Foundation DA server.
The jobs recorded `qualifiedNames=true` in their address-space results.
[Windows fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46227504862)

### OPC UA Browse validation before discovery

On 2026-11-29 KST, a Go regression compared Browse results with a connected
and a disconnected scripted DA source. The earlier adapter consulted the
source for a description with an invalid direction or reference type. A
source failure could replace the description's status. The corrected
adapter returned `Bad_BrowseDirectionInvalid` or `Bad_ReferenceTypeIdInvalid`
without querying DA for that description. A valid description in the same
request still consulted DA and kept its result in order. The regression
also checked rejected item property discovery and passed 100 race-detector
repetitions.
[OPC UA Part 4 §5.9.2](https://reference.opcfoundation.org/specs/OPC-10000-4/5.9.2)

### OPC UA unique DA Browse references

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
browsed a scripted DA inventory that repeated one branch and one ItemID.
With a page size of two, the earlier adapter returned five references
across three pages. The corrected adapter returned the three distinct
targets on two pages in source order. In all three comparisons the target
NodeIDs matched the earlier results, the reference names matched Read,
the shared item had one inverse reference to each of its two parents,
and its Float Read succeeded.

The Go regression passed 100 race-detector repetitions. It also checked
the DA type and access rights carried by a repeated item and the node
budget at exactly three distinct targets.
[OPC UA Part 3 §4.4.4](https://reference.opcfoundation.org/specs/OPC-10000-3/4.4.4)

Both Windows jobs for PR #302 recorded `uniqueReferences=true` while checking
three branches and eight leaves from the pinned OPC Foundation DA server.
[Windows fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46228674441)

### OPC UA Browse names for shared DA items

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64
browsed an item exposed under two branches by the same DA ItemID. The
second branch supplied a different name for the shared node. In three
comparisons the earlier revision returned the first branch's cached
names while Read returned the second branch's names. New Browse requests
on the corrected revision agreed with Read for name-only, display-only,
and all-fields masks. The client read the same Float and discovered both
parents. A continuation point from the first Browse retained the original
names when used after the second discovery.

Three Go tests passed 100 race-detector repetitions. The shared-item test
counted DA Browse calls and confirmed that the cached parent needed no
additional source query to return the current names.
[OPC UA Part 4 §7.29](https://reference.opcfoundation.org/specs/OPC-10000-4/7.29)

### OPC UA direct Read with a one-node budget

On 2026-11-29 KST, asyncua 2.0.1 with Python 3.15.2 on macOS arm64 connected
to the scripted source with Browse disabled and one address-space slot
available for DA items. In three comparisons, both revisions returned
`Bad_NodeIdUnknown` for the absent ItemID. The earlier revision retained
the slot and refused the next valid ItemID. The corrected revision returned
the expected Int32 and source timestamp. A second valid ItemID was refused
once the confirmed item occupied the slot, and the confirmed item stayed
readable.

Four Go tests passed 100 race-detector repetitions, covering slot reclamation
after source rejection, preservation of Browse discovery and overlapping Read
results, and the node budget.

Follow-up Go tests on macOS arm64 exercised a source outage, a deadline,
the DA registration limit, and a missing runtime result. Each first Read
kept its error status. The previous code held the one slot after those
failures and the next Read never reached DA. Tests for Write and monitored
item creation found the same retention after refusal. A successful Write
or DA group registration confirms the node before a later Read, including
when the source becomes unavailable. The correction passed 100 race-detector
repetitions with these cases, overlapping Browse and Read results, and a
source-confirmed `VT_DATE` sample whose value the adapter cannot decode.
[PR #310 Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46237175943) · [PR #310 main CI](https://github.com/jiind/opcda-access-adapter/actions/runs/46237671518)

### OPC UA subscription result

PR #53 workflow run
[`32928909002`](https://github.com/jiind/opcda-access-adapter/actions/runs/32928909002)
tested adapter head `e989553efb9d9ab8b7c3e537b54804b314c024d1` on both native x86/386
and x64/amd64. On top of the earlier UA result, each architecture passed:

- a Subscription with a requested 250 ms publishing interval revised to 250 ms
  and a keep-alive count of 3, whose revised lifetime count is at least three
  times the keep-alive count;
- a MonitoredItem with a revised queue size of **1**, matching the DA core's
  per-item coalescing;
- the server's initial snapshot delivered through Publish;
- **two change-driven notifications**, each induced by writing a distinct value
  through the UA Write service and required to arrive carrying the client handle
  the probe registered;
- the subscription deleted cleanly.

Write is enabled for the OPC UA scenario so those changes can be induced; the
fixture's `Test` items are static and would otherwise show only one snapshot.
The write-disabled default stays covered by the HTTP and gRPC scenarios.

On 2026-11-28, PR #250 head `a8eeaa6b1dd6bce4be09c3ad2384ac91ce207621`
passed with the pinned fixture on Windows Server 2025, on both 386 and amd64.
One create request for a writable `VT_R4` item returned `Bad_InvalidArgument`
for the repeated client handle and distinct MonitoredItem IDs for the two
accepted handles. Both handles received the initial value, two values changed
through typed OPC UA Write, and the restored original value through Publish.
The probe deleted the subscription. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46156299684)

PR #251 head `04ce31cdbaa939441e8c40eb1dd85459f2508f91` passed on Windows
Server 2025 with the same fixture on 386 and amd64. With the client limit set
to one notification per Publish response, the initial delivery signaled
`MoreNotifications`. Both monitors received the initial, changed, and
restored values within that limit. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46157213655)

PR #254 head `c50e733854e519890a1a0cc386c6e44c3fa0fc2e` passed on Windows
Server 2025 with the same fixture on 386 and amd64. One OPC UA session held
two subscriptions. The higher priority subscription sent its initial
keep-alive. The lower priority subscription then received the initial DA
value while the higher priority subscription was idle. The probe deleted both
subscriptions. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46159859931)

PR #257 head `a4b6df5ca3e0da2c7d15ea5e79b9f1534ddd5e32` passed on Windows
Server 2025 with the same fixture on 386 and amd64. One CreateMonitoredItems
request included a valid DA item and an unknown ItemID. The unknown item
returned `Bad_NodeIdUnknown` without a monitored item ID. The valid item's
notification arrived on the same subscription, which the probe then deleted.
[Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46162466356)

### OPC UA recovery within one session

PR #259 head `80d20256be665f0ff7e0993f883cff2b662d19a8` passed on Windows
Server 2025 with the pinned OPC Foundation fixture on 386 and amd64. The
probe kept one UA channel and session across the fixture stop, unregister,
and re-register cycle. Before the outage, the one-notification Publish limit
left one of two sampled values unsent. During the outage, device Read returned
a bad status without a value or source timestamp. Publish replaced the
pending value with `Bad_NotConnected` and sent that status to both monitored
items without values or source timestamps. Write returned `Bad_NotConnected`.

After reconnect, device Read returned a usable Float and the refused Write
value was absent. Deleting one invalidated monitor left the next two Publish
responses as keep-alives. Explicit creation recovered delivery to the surviving
and newly created monitors. The probe deleted the subscription and logged no
process values. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46164214016)

### Failed DA Read sample metadata

The staged OPC Foundation server includes a write-only Int32 item. A mixed
Device Read requests a readable Int32, an unknown ItemID, and the write-only
item in that order. The write-only item registers with canonical `VT_I4`
and access rights `2`, then Read answers `OPC_E_BADRIGHTS` (`0xC0040006`).

On 2026-11-29 KST, PR #306's test-only head
`2ebda7baa41ed6c3b3df3a018b01338bec342d48` reproduced the earlier behavior
on the 386 and amd64 fixture jobs. The gRPC result carried the failed
sample's `VT_EMPTY` placeholder as its actual type. The Windows callback
regression reproduced the same problem on both architectures.
[Fixture reproduction](https://github.com/jiind/opcda-access-adapter/actions/runs/46232528488)
· [Callback reproduction](https://github.com/jiind/opcda-access-adapter/actions/runs/46232528477)

The corrected PR head `0ac45d478824bdcd347433cb56f4d3dd14f8745c`
passed on both architectures. HTTP, gRPC, and MCP preserved HRESULT,
canonical type, and access rights, with actual type, value, Quality,
and source timestamp absent. OPC UA returned `Bad_NotReadable` with an
absent value and source timestamp. Both Windows callback tests also
confirmed that a successful `VT_EMPTY` item keeps its type.
[Fixed fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46232851096)
· [Fixed CI](https://github.com/jiind/opcda-access-adapter/actions/runs/46232851088)
[OPC DA 2.05a §4.5.5.1 and §4.6.1.1](https://scadahacker.com/library/Documents/ICS_Protocols/OPCF%20-%20OPC-DA%20Data%20Access%20Custom%20Interface%202.05A%20Specification.pdf)

### DA sample metadata when value decoding fails

The real-DA fixture provides a read-only `VT_DATE` item with Quality
`0xA1C0`. The HTTP and gRPC checks require `UNSUPPORTED_VARTYPE`, the actual
and canonical types, `S_OK`, and all bits of Quality. The OPC UA check
requires a null value and `Bad_InternalError`. In all three checks the source
timestamp must fall within the device Read window. The Windows callback
regression checks exact timestamp retention with `S_FALSE`. The gRPC
streaming and MCP Read tests exercise their client-facing encodings.
[OPC UA timestamp mapping](https://reference.opcfoundation.org/specs/OPC-10000-8/a-3-2-4)

On 2026-11-29 KST, both Windows jobs emitted `HTTP_DA_UNDECODED_SAMPLE_PASS`,
`GRPC_DA_UNDECODED_SAMPLE_PASS`, and `OPCUA_DA_UNDECODED_SAMPLE_PASS`.
The first fixture run failed the fixed timestamp expectation because the
fixture updates the timestamp during a device Read. The corrected run checked
the timestamp against that Read's window. [Initial run](https://github.com/jiind/opcda-access-adapter/actions/runs/46235609221)
· [Corrected run](https://github.com/jiind/opcda-access-adapter/actions/runs/46235750428)

### Invalid cached item handles

The Read and Write regression uses an IOPCSyncIO test double that rejects
one of two cached server handles. The first batch preserves the exact
`OPC_E_INVALIDHANDLE` and the other item's success. The next explicit
request registers only the affected ItemID and receives a usable handle
within the same two-item budget.

On 2026-11-29 KST, a macOS arm64 test harness ran the production request
and cache logic with the Windows calls stubbed. The earlier code used
the invalid handle again on the second request. The correction passed
100 race-detector repetitions of both operations. The Windows unit test
uses native call signatures and COM task-memory allocation for the
controlled replies.

The first native x86 run of PR #307, head
`f1853d54572af3c13f1083c5bb87527cf6b354d1`, returned nil AddItems output
arrays after the test callback returned success. The runtime now pins the
request buffers and COM output addresses for AddItems, Read, and Write.
The regression grows the Go stack before the test callback uses those
buffers and returns results.
[Initial x86 run](https://github.com/jiind/opcda-access-adapter/actions/runs/46233438756/job/141254122634)

### OPC UA access rights after DA re-registration

The earlier OPC UA code kept the first access rights it saw on a DA
connection. With a source that reported a replacement registration on that
same connection, the Go test observed the old `AccessLevel` and a locally
refused Write even after a successful Read with the new rights.

The corrected Go tests cover Read and Write re-registration, a delayed
old-group notification, a later Browse, and an older DA connection. The
Windows SyncIO and callback tests check the registration sequence on the
native results that supply those facts.

The next Go tests found that an invalid handle left the obsolete type in
the frontend's Write check. The corrected adapter returns `Bad_NodeIdUnknown`
for the invalid handle and admits an explicit Write of the replacement type.
The tests also cover Read re-registration, a delayed sample and Browse of
the retired metadata, and a later-arriving invalid handle for an older
registration. The targeted tests passed 100 race-detector repetitions on
macOS arm64.

The independent asyncua 2.0.1 client received `Bad_NodeIdUnknown` from a
scripted invalid handle. It read the retired `DataType` as `BaseDataType`, wrote
the replacement type explicitly, and read that type back. The full OPC
Foundation DA 2.05a fixture passed on Windows 386 and amd64 for the same PR.
[Windows fixture results](https://github.com/jiind/opcda-access-adapter/actions/runs/46238518653)

### OPC UA item properties after DA registration changes

The Go regression found that the previous `AnalogItemType` and `EURange`
remained published after an invalid handle and after a same-connection
registration changed a numeric item into a string. The stale `EURange`
allowed `CreateMonitoredItems` to send a new percent deadband to DA.

The corrected Go tests check the parent Browse type, retirement of the
`EURange` node, and `Bad_DeadbandFilterInvalid` without creating a DA group.
They also check that property discovery started before retirement returns
`Bad_OutOfService` and a fresh discovery reaches DA. Both regressions passed
100 race-detector repetitions on macOS arm64.

An independent asyncua 2.0.1 client confirmed that a new percent deadband was
refused after the scripted invalid handle and accepted after rediscovery of
the replacement item's `EURange`. The full OPC Foundation DA 2.05a fixture
passed on Windows 386 and amd64 for the same PR.
[Windows fixture results](https://github.com/jiind/opcda-access-adapter/actions/runs/46238967016)

### OPC UA item types after DA reconnect

The Go regression changed an item's canonical type from an array to a scalar
after reconnect. The frontend retained the old `DataType` and `ValueRank`
and refused the next explicit Write without consulting DA.

The corrected Go tests verify `BaseDataType` and `ValueRankAny` until the
new connection supplies the type, exactly one DA call for the explicit typed
Write, and property mapping after the source confirms the type. Both tests
passed 100 race-detector repetitions on macOS arm64. An independent asyncua
2.0.1 client also completed the explicit scalar Write on the scripted
replacement connection and read back its new type and rank.

The full OPC Foundation DA 2.05a fixture passed on Windows 386 and amd64 for
the same PR. [Windows fixture results](https://github.com/jiind/opcda-access-adapter/actions/runs/46239359730)

### gRPC Subscribe revised update rate

A gRPC client connected to a DA runtime test double with a requested rate of
250 ms and a source-revised rate of 4,294,967,295 ms. The earlier response
reported 3,600,000 ms. The corrected `created` message carries the exact
requested and revised rates through the protobuf connection.

The full OPC Foundation DA 2.05a fixture passed on Windows 386 and amd64 for
the same PR. [Windows fixture results](https://github.com/jiind/opcda-access-adapter/actions/runs/46240406800)

### gRPC Subscribe invalidation before send

The in-memory gRPC regression invalidates a DA group before its creation
response and immediately after draining an update. The earlier stream sent a
message in both cases. The corrected stream ends with `Aborted` and
`SUBSCRIPTION_INVALIDATED` before sending the next message. It requests group
release exactly once in each case.

The full OPC Foundation DA 2.05a fixture passed on Windows 386 and amd64 for
the same PR. [Windows fixture results](https://github.com/jiind/opcda-access-adapter/actions/runs/46240965414)

### DA group invalidation before COM cleanup

The Windows regression uses two active groups and a COM release callback. At
the first group release it checks that the runtime reports `disconnected` and
that both groups have ended with `SUBSCRIPTION_INVALIDATED` and discarded
their pending sets. It also checks that the runtime remains degraded and
leaves reconnect unscheduled if the watchdog fires during cleanup.

Before the correction, both Windows architectures reported `connected` at
the first group release and still had a live subscription. The watchdog
case reported `disconnected` after cleanup and scheduled reconnect.
[Windows regression before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46241483054)

The corrected revision passed the regression and the full OPC Foundation DA
2.05a suite on both architectures. [Windows tests](https://github.com/jiind/opcda-access-adapter/actions/runs/46241705255) · [Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46241705321)

### DA subscription invalidation on runtime termination

The Windows tests hold two live subscription handles when the watchdog marks
the runtime degraded or shutdown begins. Both handles must report
`SUBSCRIPTION_INVALIDATED` and discard their pending sets. They report COM
release complete only after the DA owner performs cleanup. The handoff tests
check degradation before a group is published and while the DA thread
is waiting for the caller to accept the group.

Before the correction, both architectures left both groups live in
`degraded` and `stopping` states until DA cleanup ran.
[Windows regression before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46269282336)

The corrected revision passed the Windows regression and the full OPC
Foundation DA 2.05a fixture on both architectures.
[Windows tests](https://github.com/jiind/opcda-access-adapter/actions/runs/46269466388) · [Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46269466383)

### STA message dispatch with queued DA work

One Windows regression queues a timer callback on the DA thread and then
processes 64 accepted commands. The callback must run before the final
command. A second test queues 96 messages on the test's own thread and checks
that a message-pump pass leaves some messages for `MsgWaitForMultipleObjectsEx`
to dispatch through the ordinary wait path. [Windows STA message loop](https://learn.microsoft.com/en-us/windows/win32/com/single-threaded-apartments)

Before the correction, both architectures dispatched the timer after all 64
commands and consumed all 96 queued messages in one pass.
[Windows regressions before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46270429367)

The corrected revision passed both regressions and the full OPC Foundation
DA 2.05a fixture on Windows 386 and amd64.
[Windows tests](https://github.com/jiind/opcda-access-adapter/actions/runs/46270628387) · [Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46270628402)

### DA command responses after runtime stop

The Windows regression observes accepted Browse, Read, Write, property
discovery, and property-value commands before the DA thread stops. Each
waiting caller must receive `RUNTIME_UNAVAILABLE` when its command is left
unexecuted. The response test also verifies that the waiting caller can
retrieve a published Write result or DA method error after the stop signal.

Before the correction, all five callers were still waiting after stop on
both architectures.
[Windows regression before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46271323211)

The corrected revision passed the Windows regressions and the full OPC
Foundation DA 2.05a fixture on 386 and amd64.
[Windows tests](https://github.com/jiind/opcda-access-adapter/actions/runs/46271528210) · [Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46271528219)

### DA connection state during runtime termination

The Windows tests start connection and reconnect attempts from stopping and
stopped states. They check that the status, retry count, diagnostics, and
reconnect schedule remain unaffected. The tests also publish a successful
connection after stopping, stopped, and degraded transitions and check the
retained connection generation, unavailable capabilities, and source
diagnostic. Shutdown and a late watchdog result preserve stopped status.

Before the correction, both architectures changed the terminal state and
scheduled retries. Shutdown and late watchdog notification also overwrote
stopped status.
[Windows regression before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46272345906)

The corrected revision passed the Windows regressions and the full OPC
Foundation DA 2.05a fixture on 386 and amd64.
[Windows tests](https://github.com/jiind/opcda-access-adapter/actions/runs/46272540481) · [Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46272540620)

### DA command queue during shutdown

The Windows regressions exercise command dispatch while the runtime reports
stopping and before the shutdown signal closes. The native STA loop test
then holds one synthetic call in flight, fills the command queue, and begins
shutdown. It checks that the in-flight call publishes a result, queued Write
commands remain unstarted, and stopped status reports an empty queue.

Before the correction, both architectures dispatched a queued Write after
shutdown began. After the native STA loop exited, 386 retained three queued
commands and amd64 retained four.
[Windows regression before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46273258386)

The corrected revision passed the Windows regressions and the full OPC
Foundation DA 2.05a fixture on 386 and amd64.
[Windows tests](https://github.com/jiind/opcda-access-adapter/actions/runs/46273463861) · [Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46273463816)

### DA wake event during runtime shutdown

The Windows regression starts an unconfigured runtime through its public
constructor and waits for Shutdown to complete. It checks that the owning
STA has cleared the closed wake handle, and that a delayed wake request
returns successfully after the event is retired.

Before the correction, the stopped DA thread still held the closed wake
event handle on both architectures.
[Windows regression before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46274437604)

The corrected revision passed the Windows regression and the full OPC
Foundation DA 2.05a fixture on 386 and amd64.
[Windows tests](https://github.com/jiind/opcda-access-adapter/actions/runs/46274628479) · [Windows fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46274628493)

### DA Subscribe response after runtime shutdown

The Windows regression makes a buffered DA setup error and the stopped
signal ready together. The caller receives the exact source error and
HRESULT on every selection. With no published result, the caller returns
`RUNTIME_UNAVAILABLE`.

Before the correction, both architectures returned a runtime-unavailable
error while the DA setup error was already buffered.
[Windows regression before the correction](https://github.com/jiind/opcda-access-adapter/actions/runs/46275996059) · [Correction verification](https://github.com/jiind/opcda-access-adapter/pull/325)

### COM reentry in setup and discovery

The Windows regression callbacks grow the Go stack before accessing the
call's buffers. The subscription test checks a default and explicit
percent deadband, the group handle and revised update rate, and the active
item's exact registration metadata. The Browse test checks a result followed
by the end of enumeration. The property test checks the input ItemID and
property IDs, and verifies success and a raw per-property failure in the
same batch. The existing SyncIO test exercises the shared AddItems call.

The 386 compiler's escape report confirms that the call boundary keeps the
subscription deadband, Browse and property outputs, and numeric SAFEARRAY
element storage on the heap. Browse and local registration enumeration
reset their pinned output slots before asking for another result.

PR #308 head `3248f05b8e3d0bc6285617cb6a6822715b1347a2` passed both fixture
jobs as PR merge `4357bae`. All eight CI jobs passed on the PR and on main
`b7b033f1ab02e86504e00701c70c59d48c8e041f`.
[Fixture](https://github.com/jiind/opcda-access-adapter/actions/runs/46235083543)
· [PR CI](https://github.com/jiind/opcda-access-adapter/actions/runs/46235083208)
· [Main CI](https://github.com/jiind/opcda-access-adapter/actions/runs/46235438526)

### DA error code result

PR #71 workflow run
[`33069731246`](https://github.com/jiind/opcda-access-adapter/actions/runs/33069731246)
ran `internal/validation/daerrorprobe` against the fixture on both native
x86/386 and x64/amd64. **Both architectures produced identical results.**

All thirteen rows of OPC 10000-8 Tables A.4 and A.5 are bound. Three of them come
out of this server. For each observed row the probe fed the
HRESULT the source really returned to the real mapping function and required the
table's answer:

| Row | Result |
|---|---|
| `OPC_E_UNKNOWNITEMID` | **observed** — source answered `0xC0040007` on Read, mapped to `0x80340000` `Bad_NodeIdUnknown` |
| `OPC_E_BADRIGHTS` | **observed** — source answered `0xC0040006` on Write, mapped to `0x803B0000` `Bad_NotWritable` |
| `OPC_E_INVALID_PID` | **observed** — source answered `0xC0040203` for a property identifier the item does not have, mapped to `0x80350000` `Bad_AttributeIdInvalid` |

The third row became observable only when the adapter began reading item
properties. It had been recorded as unreachable *because* Table A.1 was not
implemented, and that reason outlived the limitation it described — the probe
went on asserting it for two changes after it stopped being true. Implementing a
feature can make a previously unreachable path reachable, and a recorded reason
is a claim that has to be revisited when the thing it depends on changes.

Three rows were provoked and this source does not produce them. That is a fact
about this server, not a gap in the adapter:

| Row | What this source did instead |
|---|---|
| `OPC_E_INVALIDITEMID` | answers `OPC_E_UNKNOWNITEMID` for malformed ItemIDs; it does not distinguish malformed from absent |
| `OPC_E_RANGE` | accepted an out-of-range value of the item's own canonical type |
| `OPC_S_CLAMP` | same — it stored the value rather than clamping it |

Seven further rows were unobserved in that probe. The table describes the
request paths and fixture conditions used for that run:

| Row | Probe conditions |
|---|---|
| `OPC_E_BADTYPE`, `DISP_E_TYPEMISMATCH`, `DISP_E_OVERFLOW` | ADR-0004 requires the requested VARTYPE to equal the canonical one and answers `TYPE_MISMATCH` itself, so the source is never asked to convert anything. The probe **demonstrates** this: it attempts the mismatched Write and requires the adapter to refuse it with no source HRESULT attached. |
| `OPC_E_INVALIDHANDLE` | clients supplied ItemIDs, and the fixture retained its registered handles throughout that probe |
| `OPC_E_NOTSUPPORTED` | a 2.05a Write carries a value only, never a quality or timestamp |
| `E_OUTOFMEMORY` | requires real memory exhaustion |
| `E_ACCESSDENIED` | activation-level on this source, not per item |

No value read from the source is printed by the probe. The extreme value written
to provoke `OPC_E_RANGE` is written back on the same path, and that restoring
Write is required to succeed so the fixture is not left altered.

Running this also exposed a defect in a different probe. `opcuaprobe` asserted
against the source the instant its session activated, while `grpcprobe` had
always waited for the source to connect first. The UA listener accepts as soon
as it is bound, which is earlier, so the UA probe had been racing since it was
written; the added work ahead of it made it lose, on 386, with Browse correctly
answering `Bad_NotConnected`. It now waits through that status for a bounded
30 s.

### Branch identifier result

The fixture names its branch, so the change that obtains a branch's ItemID from
`GetItemID` is exercised on every real-DA run:

```
GRPC_REAL_DA_PASS ... namedBranches=1
opcua address space annexA branches=1 named=1 leaves=3
```

That number is evidence rather than decoration. Three separate places asserted
that a branch has no ItemID — the gRPC frontend, the HTTP structural check, and
the gRPC probe — and each of them failed when branches started carrying one.
**Their failing is what proved `GetItemID` answers for a branch on a real
server**, which is what A.3.1.2 assumes.

How many branches a source names is reported, never required: naming one is the
source's decision. What is required is the adapter's part — an ItemID reported
as present is never empty.

### HTTP item property result

The real-DA run exercises the HTTP property endpoints alongside the gRPC ones,
reporting the same identifiers the source offered:

```
HTTP_ITEM_PROPERTIES_PASS offered=5,6,7,8 valuesLogged=false
```

The gRPC probe covers the DA path; this covers the JSON the HTTP frontend
produces, which that probe cannot see — that an available property always
carries a `dataType`, that a result never contradicts its own `valuePresent`,
and that a failed property carries no value.

### DA item property result

PR #82 exercised the DA item property path against the fixture on both native
x86/386 and x64/amd64. Both reported the same thing:

```
grpc item properties offered=5,6,7,8 read=5,6,7 empty=8 sourceRefused=none unrepresentable=none
```

This is the first time the COM code behind it ran against a real server at all.
`IOPCItemProperties::QueryAvailableProperties` and `::GetItemProperties`, the
`VARIANT` array the second returns, the per-property `HRESULT` array beside it,
and the release of both had never executed: the OPC UA path stops before them
because this fixture offers nothing Table A.1 maps, and the DA-native endpoints
were new.

| Property | Result |
|---|---|
| 5 Access Rights, 6 Scan Rate, 7 EU Type | answered with a value |
| 8 EU Info | **answered successfully with no value** |

The last row is the interesting one, and it found a defect. A source can offer a
property, be asked for it, succeed, and give nothing — an empty VARIANT is an
answer. Both frontends were collapsing that into the same shape as a refusal,
reporting `ok=false` with a successful HRESULT and no error code to explain it.
Value presence is now its own bit, for the same reason a Read timestamp's is.

The probe records the identifiers rather than counts, and separates the three
ways a property can fail to carry a value — the source refused it, the source
answered with nothing, or the adapter cannot represent what it said. An earlier
run printed `refused=8:0x00000000`, a refusal with a successful HRESULT, which
is what prompted the split.

### Table A.1 "Other Properties" result

With Table A.1's last row implemented, the fixture's items expose their DA
properties over OPC UA and the probe reads every one:

```
opcua item properties tableA1=none unnamed=9 described=0 valuesLogged=false
```

Nine property nodes across three items — Scan Rate and EU Type on each, plus
Access Rights where the source offers it as a property the nine named rows do
not claim. Every one is a `PropertyType` variable that answers a Read; a bad
status carries no value and a good one carries a value.

`tableA1=none` beside it is not a contradiction. It counts the **nine named**
rows, and this fixture offers none of the DA properties they are built from —
which is what the row below records. The two numbers together are the fixture's
whole answer about Table A.1: nothing for the named rows, everything for the
unnamed one.

### Table A.1 item property result

PR #76 ran `opcuaprobe`'s Table A.1 check against the fixture on both native
x86/386 and x64/amd64. Both reported the same thing:

```
opcua item properties tableA1=none described=0 valuesLogged=false
```

The PR #76 fixture offered none of the named Table A.1 properties. The
configuration and capability response explain the result.

- The pinned fixture configuration
  (`Source/Test/TestServer/OpcTestServer.config.xml` at the ADR-0006 commit)
  defines exactly one property on its items — `PropertyID="6"`, Scan Rate.
  Table A.1 maps none of properties 1 to 8 onto a UA property, so there is
  nothing for the adapter to expose.
- `capabilities.properties` reports `supported`, so the interface is present and
  was asked; the answer is that these items have no such properties.
- `TestBrowsingAnItemExposesItsTableA1Properties` covers the whole path —
  Browse asks the populator, the populator asks the source, the address space
  gains the nodes, and the same Browse reports them — so a broken path would
  fail in ordinary CI rather than look like this.

The larger sample configuration shipped in the same repository
(`Source/Shared/SampleServer205/OpcDa20Server.config.xml`) does define High EU
and Low EU on several items, which is what an `EURange` is built from. It is not
the configuration ADR-0006 pins for validation, and swapping it would mean
running against something other than the audited upstream artifact, so it has
not been swapped.

The manual Graybox result above supplied a second server and exercised real
`IOPCItemProperties` responses through the UA address-space path. It verified
the item-description path and the omission of unnamed or unmapped properties,
and returned `tableA1=none` for the named Table A.1 properties. The later
analog fixture run below records a named `EURange` property.

### OPC UA analog properties and percent deadband

PR #263 head `9a7ed4b9d9c4d3033670d97f23b5cfdaea74d2cd` passed on Windows
386 and amd64 with the source-built OPC Foundation DA 2.05a TestServer. The
staged configuration added one writable Float with the sample's analog EU
properties. [Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46166663991)

- Browse, device Read, and a second Browse discovered `EURange` as soon as
  Read learned the canonical VARTYPE. Reading the property returned the
  configured Low and High EU as an OPC UA Range.
- CreateMonitoredItems accepted the analog item's percent deadband. The
  non-analog item and the NaN filter returned `Bad_DeadbandFilterInvalid` in
  the same request.
- Device Read confirmed the below-threshold Write. Two Publish keep-alives
  arrived without a data notification. The above-threshold Write produced
  the expected notification on the registered handle.
- The probe restored the initial value, confirmed it through Read and Publish,
  and deleted the subscription. Both jobs completed the full four-frontend
  fixture suite without logging process values.

### Third-party OPC UA client interoperability

The two results above were produced by this project's own codec talking to this
project's own server, which agree with each other by construction. **Three**
independent third-party clients now run against the UA frontend over a scripted
DA source — all as interop clients only, as design §5.2 permits, with nothing
in the adapter linking against any of them:

| Client | Version | Checks | Runs in CI |
| --- | --- | --- | --- |
| [asyncua](https://github.com/FreeOpcUa/opcua-asyncio) (Python) | 2.0.1 | 157 | yes |
| [open62541](https://github.com/open62541/open62541) (C) | 1.5.7 | 137 | yes |
| [OPC Foundation .NET stack](https://github.com/OPCFoundation/UA-.NETStandard) | 1.5.378.156 | 140 | yes |

See [docs/validation/ua-client-interop.md](ua-client-interop.md) for
what they check and `scripts/interop/run.sh` to run them. The asyncua count
comes from a run on 2026-11-29 KST with Python 3.15.2 on macOS arm64. All three
scripted source configurations passed the negative, zero, and signed 32-bit
maximum `maxAge` cases. The other two client counts were confirmed by PR #282.
[CI run](https://github.com/jiind/opcda-access-adapter/actions/runs/46205654535)

All three are gated now. Until they were, only two were: `run.sh` skips a client
whose toolchain is absent rather than failing, which is right for a developer
running one of them, and the runner had Python and dotnet but no open62541
build. Gating it found a stale assertion on its first run — a two entry
`NamespaceArray`, from before index 1 was reserved for the local server. The
other two clients were corrected when that reservation landed, because they ran.
That is the same failure the interop job was added to CI to prevent, recurring
for the one client the job did not reach.

Together they found six defects the Go suite could not see. Four came from
asyncua: an `OpenSecureChannel` reply naming no security policy, so **no
third-party client could connect at all**; `Browse` ignoring `includeSubtypes`,
so a generic hierarchical walk found nothing; `Publish` answering immediately
rather than holding the request, which turned the client into a busy loop of
3,874 exchanges in 40 seconds; and the standard `Server` object being absent,
so the client's liveness probe failed.

Two more came from the other clients **against a server asyncua already
passed**, which is the argument for having more than one: the Foundation's own
stack refused the endpoint with `Bad_IdentityTokenInvalid`, because unspecified
strings were written as zero-length rather than null and Table 192 forbids
specifying `issuedTokenType` on an `ANONYMOUS` policy; and open62541 could not
connect at all, because it deliberately sends no session nonce on an unsecured
channel. The first is a plain defect and is fixed. The second is recorded as a
**deliberate deviation** — an absent nonce is accepted only under
`SecurityMode None`, where the clause's own rationale for the field does not
apply — and the validation doc explains it so it can be reversed by decision
rather than discovered by accident. All are covered by regression tests.

What this is evidence for: three third-party clients, one of them the OPC
Foundation's own, interoperate with this server on connection, browse, read,
write, subscription, and the standard Server object. What it is not evidence
for: the DA side, which is scripted here and validated separately on Windows;
any security policy other than `None`; or conformance. Three clients are not
the OPC Foundation's Compliance Test Tool, and **no "OPC UA Certified" or "OPC
UA Compliant" claim is made**. UA Expert is not tested: Unified Automation
distributes it only to registered users, so it could not be obtained without
creating an account.

### Phase 7 gRPC Subscribe streaming result

PR #34 workflow run
[`32809889799`](https://github.com/jiind/opcda-access-adapter/actions/runs/32809889799)
tested adapter head `a24c0eca5ab598028d413ef04276c1567257431e` on both native x86/386 and
x64/amd64. The write-enabled gRPC scenario drove the server-streaming
`Subscribe` RPC against the fixture. Each architecture passed:

- a `created` message reporting the subscription identity, connection
  generation, all three items active with canonical type and access rights, and
  the requested `250ms` rate revised by the server to `300ms`;
- the server's initial snapshot delivered over the stream with raw Quality,
  timestamp presence, VARTYPE, canonical type, and HRESULT preserved;
- two change-driven notifications induced through the ordinary typed Write
  path, since the fixture's `Test` items are otherwise static;
- the coalescing bound, with no update carrying more values than the
  subscription's item count;
- `subscription_count` returning to zero after the client closed the stream,
  showing the DA group is released by stream end alone with no explicit
  unsubscribe RPC;
- no process value in any probe output.

This is fixture evidence for the OPC Foundation DA 2.05a test server, not a
broad vendor-compatibility claim.

### gRPC recovery within one client connection

PR #261 head `8d2c0897988add5563ed3eda413945fc5eed716c` passed the
source-built OPC Foundation DA 2.05a fixture on Windows 386 and amd64.
The probe compared two changed Float values with their Subscribe
notifications, then verified restoration by device Read and notification.
[Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46165419743)

- The same gRPC client stayed open while the controller stopped and
  unregistered the fixture. Device Read returned `Unavailable` with no
  response data. The old stream ended with `Aborted` and
  `SUBSCRIPTION_INVALIDATED`. A typed Write returned `Unavailable` and
  `RUNTIME_UNAVAILABLE`.
- After re-registration, Status showed a newer connection generation and
  reconnect count with zero groups. The refused Write was absent from device
  Read.
- An explicit Subscribe created a new identity and delivered the current
  value in the new generation. Cancelling it returned the active group count
  to zero. The probe kept process values out of the logs.

### Phase 6 gRPC frontend result

PR #29 workflow run
[`32752269529`](https://github.com/jiind/opcda-access-adapter/actions/runs/32752269529)
tested adapter head `b83b7c2b159194cbac94ce66f52b325b9c22031f` on both native
x86/386 and x64/amd64 before merge SHA
`21345739af98de981d12de36c6805f64e5b502ff`. Each architecture passed:

- typed gRPC Status with the exact selected CLSID, connection generation,
  Browse/Read/Write capabilities, Write enablement, and listener state;
- root and nested DA Browse with exact ItemIDs;
- an ordered known/unknown ItemID device Read preserving `VT_I4`, raw Quality
  `192`, timestamp presence, successful HRESULT, and `OPC_E_UNKNOWNITEMID`;
- default-disabled Write before source access, canonical type mismatch, safe
  typed `VT_R4` value Write, and `OPC_E_BADRIGHTS` on the read-only `VT_BSTR`;
- explicit gRPC guided setup, strict version 2 exact-CLSID configuration,
  automatic LocalService execution, lifecycle Event Log metadata, cleanup,
  and exactly one IPv4 loopback listener; and
- no process values in the probe or adapter logs.

Both source and staged fixture trees passed Microsoft Defender custom scans.
The same jobs passed the established HTTP semantics, failure/reconnect/load,
and 200-Read soak regression. This result covers the pinned fixture only; it
does not validate third-party vendors, TLS/authentication, Subscribe, OPC UA,
or external network exposure.

### What the adapter adds to a Read

`latencyprobe` runs in-process against the fixture and timestamps the
boundaries of a DA command's life, so the adapter's share is separable from the
source's call rather than estimated around it. Workflow run
[`33980592074`](https://github.com/jiind/opcda-access-adapter/actions/runs/33980592074),
2,000 Reads per case after a warm-up.

| | 386 | amd64 |
|---|---:|---:|
| **adapter share** | **54.2 µs** / **38.1 µs** | **36.7 µs** / **33.6 µs** |
| source COM call | 128.2 µs / 444.7 µs | 70.5 µs / 278.5 µs |
| Read end to end | 201.8 µs / 499.6 µs | 128.2 µs / 325.2 µs |

Each cell is a batch of one and a batch of a hundred. The adapter's share does
not grow with the batch; the source's call does, which is the argument for
reading in batches and has nothing to do with this adapter.

Read the means. The runner's clock ticks about every 300 µs, which is coarser
than the number being reported, so the probe reports a mean computed from a
running sum and prints the resolution it observed. A percentile here would be
quantised to the tick and say nothing.

The gRPC frontend adds its own encoding cost on top, measured separately
against a source replaced by an immediate answer: p50 89 µs for a batch of one
and 301 µs for a hundred, on one developer machine over loopback.

**These are the fixture's numbers.** A vendor server's device read is its own,
and this table says nothing about it — which is the same rule the rest of this
document applies to every other fixture result.

### Long-running resource result

Workflow run
[`32630548279`](https://github.com/jiind/opcda-access-adapter/actions/runs/32630548279)
at adapter head `995c387cb977a37ab80ecd0fc5deb2f4a98e191d` repeated the complete
scenario and then passed 100,000 device Reads per architecture. The x86 job
took 3m04s overall and observed adapter handles `+18`, adapter private bytes
`+5,373,952`, server handles `0`, and server private bytes `-208,896`.
The x64 job took 3m40s overall and observed adapter handles `+18`, adapter
private bytes `+5,787,648`, server handles `+4`, and server private bytes
`+12,288`. All were below the explicit absolute and growth ceilings; no
operation failed and no process value was logged.

### Final main confirmation

Workflow run
[`32632091320`](https://github.com/jiind/opcda-access-adapter/actions/runs/32632091320)
repeated the complete 100,000-Read scenario at main SHA
`9e8928d729300a67197da35e7bfee6623a861495`. Both source and built-output
Defender scans found no threats. The x86 result observed adapter handles
`+16`, adapter private bytes `+5,287,936`, server handles `0`, and server
private bytes `-200,704`; the x64 result observed adapter handles `+18`,
adapter private bytes `+5,730,304`, server handles `+4`, and server private
bytes `+20,480`. VARTYPE, Quality, timestamp presence, HRESULT, Browse,
Write, outage, and reconnect observations matched the recorded result above.

### Windows HTTP and failure stability result

Workflow run
[`32634777223`](https://github.com/jiind/opcda-access-adapter/actions/runs/32634777223)
passed the bounded stability profile on Windows Server 2025 for adapter head
`ccc28487dfc33e1767e3f42c547a6d59a5ae4ca4` on both native x86/386 and
x64/amd64. Each architecture passed:

- normal status, exact nested Browse identity, and ordered partial device Read
  semantics against the real DA fixture;
- malformed/trailing JSON, unknown fields, invalid UTF-8, unpaired surrogate,
  embedded NUL, invalid source/filter/method/path, oversized body/batch/ItemID,
  and excessive Browse-depth rejection;
- 48 incomplete-header connections plus an oversized header. Windows rejected
  the oversized header by closing the connection, and the adapter immediately
  returned a healthy status; all incomplete headers were closed after the
  configured five-second header timeout;
- 5,000 no-delay sequential device Reads and 3,200 mixed requests from 16
  concurrent workers;
- deterministic overload with all 32 HTTP request slots occupied: the next 16
  requests returned bounded frontend `QUEUE_FULL`, and status plus ten device
  Reads succeeded after the blocking connections were closed;
- three consecutive real source unregister/re-register cycles. No successful
  stale value was returned, unavailable state was observed, generations
  advanced through 3, 4, and 5, and the known ItemID was lazy-registered after
  every recovery;
- the normal Browse/Read/Write scenario and a final 200-Read bounded soak.

The x86 HTTP profile completed in 10.873s and observed adapter deltas of `+8`
handles and `+5,640,192` private bytes; server deltas were `0` handles and
`+45,056` private bytes. The x64 profile completed in 10.153s and observed
adapter deltas of `+8` handles and `+6,463,488` private bytes; server deltas
were `+6` handles and `+172,032` private bytes. These samples include the
failure cycles, stability profile, and final soak and remained below the
explicit harness ceilings. Both source and built fixture scans reported no
Microsoft Defender threats. This antivirus result is a bounded observation,
not proof that arbitrary code is harmless. No process value was logged.

Final-main workflow run
[`32635274825`](https://github.com/jiind/opcda-access-adapter/actions/runs/32635274825)
repeated the entire profile at merge SHA
`f55b4bb8e8c092fa2a21f4f35089a14703c81a8d`. The x86 profile completed in
9.322s with adapter deltas of `+16` handles and `+6,725,632` private bytes;
server deltas were `0` handles and `+32,768` private bytes. The x64 profile
completed in 10.26s with adapter deltas of `+16` handles and `+5,763,072`
private bytes; server deltas were `+4` handles and `+143,360` private bytes.
Both architectures passed all semantic, abnormal-input, timeout, rapid,
concurrent, backpressure/recovery, source-failure, and soak assertions, and
both source/output Defender scans found no threats.

### Local registration detection result

PR #24 workflow run
[`32706109366`](https://github.com/jiind/opcda-access-adapter/actions/runs/32706109366)
executed at adapter head `387ba9c269848035980b544cb816dafdef92d2d1`
on ephemeral GitHub-hosted Windows Server 2025 VMs. On both x86/386 and
x64/amd64, the matching detector returned the pinned fixture's exact registered
ProgID and CLSID exactly once. The fixture process count was zero immediately
before and after the command, so registration detection did not activate that
vendor server. Native repeated COM lifecycle tests also passed on both
architectures in CI run
[`32706109315`](https://github.com/jiind/opcda-access-adapter/actions/runs/32706109315).

This observation confirms bounded local component-category enumeration for
the pinned fixture only. A detected registration is not evidence that the
class can activate, that its COM permissions are sufficient, or that its DA
behavior is compatible, so it does not add or upgrade a matrix PASS row.

### Guided setup and Windows Service result

PR #26 workflow run
[`32734190245`](https://github.com/jiind/opcda-access-adapter/actions/runs/32734190245)
executed at adapter head `0fc3684128919ff28f94b9257c0dbc30e34ae328`
on ephemeral GitHub-hosted Windows Server 2025 VMs. Both native x86/386 and
x64/amd64 jobs passed the following assertions against the pinned fixture:

- guided setup displayed the registered fixture and required an explicit
  numeric source selection even though it was the intended candidate;
- HTTP/JSON and Windows Service were selected explicitly, followed by a final
  confirmation before mutation;
- the bounded version 1 configuration contained the fixture's exact CLSID,
  loopback HTTP listener, and `writeEnabled: false`;
- SCM reported automatic start, the `NT AUTHORITY\LocalService` account, and
  an image path using the internal `service run` entry point;
- the service reached connected state through local COM and completed a device
  Read of the known fixture ItemID without enabling Write;
- at least one bounded lifecycle record appeared under the service's Windows
  Application Event Log source; and
- uninstall stopped and deleted the service, removed the Event Log source, and
  the harness removed its temporary configuration directory.

The same jobs then passed the complete foreground semantic/failure regression,
including Browse, ordered partial Read, disabled/typed/denied Write, three real
source outage/reconnect cycles, 5,000 rapid Reads, 3,200 mixed concurrent
requests, bounded overload recovery, and a final 200-Read soak. This proves
that the pinned fixture accepted LocalService under the runner's local COM
permissions. It does not prove that another vendor's AppID launch/access or
RunAs policy will accept that identity, and setup did not modify DCOM security
or fall back to a more privileged account.

This result validates the scoped v0 path against this specific official test
fixture only. Third-party/vendor servers and non-Good Quality observations
remain untested; compatibility must not be inferred for them.

PR #249 head `1074097957215191f9ada979b106d1bd78653552` passed guided
Windows Service checks for HTTP, gRPC, and OPC UA on 386 and amd64. Each
service used `LocalService`, automatic start, the selected fixture CLSID,
and a single loopback listener. The OPC UA service activated a session,
browsed and read from the local DA fixture, and returned `Bad_NotWritable`
for a scalar Write while Write was disabled. Each service recorded listener
startup and DA connection separately. Uninstall removed each service and
its Event Log source. A separate unit test passed with temporary Event Log
write failures and verified that successful records were written once.
[Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46143341751)

### Windows Service startup rollback and retry

On 2026-11-29 KST, PR #269 head
`907104e69e338f6800b08a6906e641adaf75f7b0` passed these cases on Windows
Server 2025 with both the 386/x86 and amd64/x64 adapter and fixture pairs.
The harness reserved the chosen loopback ports for the installation attempts
and used temporary service names and configuration files.
[Fixture run](https://github.com/jiind/opcda-access-adapter/actions/runs/46179106775)

| Scenario | Observed result on both architectures |
|---|---|
| Start with the selected port occupied | Guided setup for HTTP, gRPC, and OPC UA exited with code `1` and SCM startup status `win32=1 service=0`. It removed the attempted service and Event Log source registrations, kept the saved version 4 configuration, and left a port bind error in the Application Event Log. |
| Retry after releasing the port | `service install` with the same name and configuration reached `Running` under `LocalService` with automatic startup. The file hash matched the saved configuration. Each frontend accessed the OPC Foundation DA server and recorded separate listener-started and DA-connected events. |
| Retry again while the service is running | The duplicate name was refused with exit code `1`. The original PID, command line, account, startup type, and config file hash were preserved. |
| Existing Event Log source during HTTP service installation | The installer refused the duplicate Event Log source with exit code `1`. The fixture's pre-existing registry key contents were preserved and the attempted service registration was removed. |
| Uninstall after a successful retry | The service and its Event Log source were removed for all three frontends. |

Both jobs emitted `SERVICE_STARTUP_ROLLBACK_PASS` for each applicable frontend,
`SERVICE_EVENT_SOURCE_COLLISION_PASS`, and `REAL_DA_VALIDATION_PASS`.

PR #270 head `2fd9a19d23fd266c363f2a9cd08bef95788ad67c` repeated the
occupied-port cases on both architectures with guided setup and direct
`service install`. All 12 attempts exited with code `1` and printed the
selected frontend, loopback address and port, Winsock `10048`
(`WSAEADDRINUSE`), and the Application Event Log source. Each frontend
recorded both bind errors in the log, removed the attempted registrations,
and passed a retry with the original configuration after the port was freed.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46180132226/job/141087594937),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46180132226/job/141087594760)

### Windows Service automatic port assignment

On 2026-11-29 KST, PR #271 head
`84307f00c1cc389da08bdde30fde7ef8ad4e4fc4` exercised HTTP and gRPC
with a configured listener of `127.0.0.1:0`. Each guided installation was
removed and installed again with the same service name and saved file. Both
commands printed the active address for each execution.
[386 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46181173855/job/141090821949),
[amd64 job](https://github.com/jiind/opcda-access-adapter/actions/runs/46181173855/job/141090821667)

| Adapter architecture | Frontend | Port printed by guided setup | Port printed by direct reinstall |
|---|---|---:|---:|
| 386 | HTTP | 51504 | 51507 |
| 386 | gRPC | 51511 | 51514 |
| amd64 | HTTP | 63615 | 63617 |
| amd64 | gRPC | 63624 | 63626 |

All eight addresses matched the listening socket owned by the running service
and the corresponding new listener-started event. Each address supported a
Device Read from the selected OPC Foundation DA fixture. The configuration
retained `127.0.0.1:0` and its hash matched across installs. Uninstall removed
the temporary service and its Event Log source each time. Both architectures
emitted `SERVICE_ASSIGNED_PORT_PASS` for HTTP and gRPC.

## Real-DA validation procedure

1. On the same Windows machine as an installed DA server, build the matching
   adapter architecture (`windows/386` for a 32-bit-only registration,
   `windows/amd64` where applicable).
2. Run `opcda-access-adapter detect` and record whether the intended local
   `OPC_DA_20` registration appears with its exact CLSID and ProgID. Confirm
   that detection alone does not start the vendor server process. Registration
   detection is not a compatibility PASS.
3. Set exactly one source identifier:

   ```powershell
   $env:OPCDA_SOURCE_PROG_ID = "Vendor.Server.1"
   # or
   $env:OPCDA_SOURCE_CLSID = "{00000000-0000-0000-0000-000000000000}"
   ```

4. Start the adapter with its default loopback listener. Check `GET
   /v1/status`, then Browse root and a nested branch if Browse is supported.
5. Read a known item, a batch with at least one invalid ItemID, and an item
   with non-Good Quality where available. Record exact VARTYPE, Quality,
   Timestamp presence, and HRESULT.
6. Confirm Write is rejected while disabled. Enable it only against a safe
   test item, verify type mismatch and access-denied behavior, then a typed
   value Write.
7. Restart the DA server, observe an unavailable result during disconnect,
   then verify `disconnected` during backoff/`reconnecting` during an attempt,
   an increased reconnect count, a strictly newer connection generation, and
   lazy re-registration rather than old-handle reuse. Do not accept any
   last-good value during the outage.
8. Check `capabilities.subscribe` in status. The adapter probes the group's
   `IOPCDataCallback` connection point at connect time and never advertises
   Subscribe without it. If it is false, record **UNSUPPORTED** in the Subscribe
   column rather than FAIL: a synchronous-only DA 2.0 server is a legitimate
   source for Browse, Read, and Write. Confirm that a Subscribe attempt is
   refused immediately as `SUBSCRIBE_UNSUPPORTED` instead of failing late.
9. If Subscribe is supported, open a gRPC Subscribe stream against a safe item
   set. Record the requested rate, the server's revised rate, per-item activation
   status, and whether the source delivers an initial snapshot, change-driven
   notifications, or both. Then close the stream and confirm
   `subscription_count` returns to zero.
10. Repeat the required scenarios for each applicable adapter architecture and
   record actual PASS/FAIL/BLOCKED results in the table above.
11. For soak validation, repeatedly exercise a bounded safe Read batch while
   monitoring process private bytes, handle count, goroutine count, and
   request errors. Exercise Browse and an authorized safe Write at controlled
   intervals. Do not persist response values; record only duration, counts,
   resource deltas, and failure metadata. A VM without an installed real DA
   server cannot satisfy this step.

### Vendor variations to record

The fixture results above cover one server. These are the behaviors most likely
to differ on a third-party server, and each should be recorded as an exact
observation rather than used to change source semantics.

| Variation | What to record | Adapter behavior today |
|---|---|---|
| No `IOPCDataCallback` connection point | `capabilities.subscribe` false | Probed at connect; Subscribe refused as `SUBSCRIBE_UNSUPPORTED`. Over OPC UA this is `Bad_ServiceUnsupported`. |
| No `IOPCItemProperties` | `capabilities.properties` `unsupported` | Probed at connect. Property reads are refused as `PROPERTIES_UNSUPPORTED`; the source is working correctly and simply has no properties to offer. OPC 10000-8 Table A.1 cannot be mapped for such a source, and nothing about the item's value, quality, timestamp or access rights is affected — those come from Read, Subscribe and `AddItems`. |
| No `IOPCBrowseServerAddressSpace` | `capabilities.browse` `unsupported` | Browse refused as `BROWSE_UNSUPPORTED`, and over OPC UA as `Bad_ServiceUnsupported`. The UA address space stays empty, but a client that knows its ItemIDs can still read, write and monitor them: a UA node identifier carries the exact ItemID. |
| An item's canonical type or access rights never reported | the node's `DataType` and `AccessLevel` before any Read | DA reports both in `AddItems` rather than Browse, so a browsed node knows neither. The source decides both until a Read or notification teaches the adapter. |
| Different revised update rate, or a rate the server refuses | requested and revised values | The server's revised rate is reported unchanged, including as a UA MonitoredItem's `revisedSamplingInterval` |
| Non-Good Quality | the exact raw 16-bit Quality | Passed through as data, never a transport failure |
| Absent source timestamp | `timestampPresent` false with a zero timestamp | Presence is an independent bit; no timestamp is synthesized |
| Scalar VARTYPE outside the supported set | the exact raw VARTYPE | Explicit `UNSUPPORTED_VARTYPE`; never coerced or narrowed |
| Vendor-specific disconnect HRESULT | the exact operation and HRESULT from `lastError` | **Not recognized as a disconnect.** Per ADR-0005 the adapter does not guess: an unrecognized HRESULT stays a source error, so the runtime keeps reporting `connected` and does not reconnect until the process restarts. Recording the exact HRESULT is what justifies adding it. |
| A per-item HRESULT other than `OPC_E_BADRIGHTS` or `OPC_E_UNKNOWNITEMID` | the exact HRESULT, the operation, and the UA status the client saw | All thirteen rows of Part 8 Tables A.4 and A.5 are bound, but only those two have been observed from a real server. The other eleven are transcribed from the specification with values checked against `opcerror.h`; seeing one confirms a row rather than adding it. |
| `AppID`/`RunAs` that refuses `NT AUTHORITY\LocalService` | the exact activation HRESULT and the DCOM event | Setup never edits COM/DCOM or firewall permissions; run the adapter in the foreground under an account the vendor policy permits |

Adding a row to the matrix requires an executed result on that server. Do not
infer vendor-wide compatibility from one installation, and do not place process
values in this document.

## Automated isolated fixture

The manual `Real OPC DA validation` GitHub workflow builds the OPC Foundation
DA 2.05a test server from a pinned, reviewed source commit and registers it by
local COM on an ephemeral Windows VM. It covers both native x86/386 and
x64/amd64 paths. See the [execution procedure](real-da-windows.md)
and [fixture/supply-chain decision](../design/adr/0006-real-da-validation-fixture.md).

The workflow file existing in the repository is not a test result. Add a row
to the matrix only after an actual run passes, and include its immutable run
URL and commit SHA. Never copy response values into the matrix or workflow
logs.
