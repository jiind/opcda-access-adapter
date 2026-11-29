# Current architecture

The adapter runs beside one local OPC DA server on Windows. One explicitly
selected frontend provides client access while retaining source identifiers,
types, errors, and quality.

This page describes the current implementation. The numbered [design baseline](design/baseline.md)
records the original plan; [ADRs](design/adr/README.md) record later decisions.

## Components

```text
HTTP/JSON, gRPC, OPC UA, or MCP stdio
                 |
          selected frontend
                 |
          DA-native Runtime
                 |
      dedicated COM-owning thread
                 |
             local COM
                 |
          one OPC DA server
```

| Code | Responsibility |
|---|---|
| `cmd/adapter` | CLI, setup, foreground execution, Windows Service dispatch |
| `internal/app` | Configuration, frontend selection, process lifecycle |
| `internal/opcda` | COM ownership, DA operations, handles, reconnect, subscriptions |
| `internal/frontend/http` | HTTP validation and DA-native JSON responses |
| `internal/frontend/grpc` | Typed unary RPCs and server-streaming Subscribe |
| `internal/frontend/mcp` | Bounded stdio MCP session and DA tools |
| `internal/frontend/dajson` | Shared HTTP/MCP value and metadata encoding |
| `internal/opcua` | UA transport, sessions, address space, mappings, subscriptions |
| `api/opcda/v1` | Protobuf contract and generated bindings |
| `internal/validation`, `scripts` | Probes, independent client checks, release tooling |

The runtime does not depend on a frontend. Frontends translate requests and
encode results; they do not add routing, tag mapping, scaling, persistence,
or a common industrial model.

## Selection and execution

The source is one explicit ProgID or CLSID. Activation is local only. `detect`
lists bounded local DA 2.0 registrations without activating or selecting a server.

Each process selects HTTP, gRPC, OPC UA, or MCP. HTTP is the default. MCP is
inactive until selected; it then runs stdio without other frontend listeners.
Network frontends support Windows Service mode. An MCP client launches and
owns its stdio process.

Setup writes configuration version 4. Versions 1–3 remain readable within their
frontend scope. File execution does not merge environment settings. See [setup](operations/setup.md).

## COM ownership

A dedicated locked OS thread owns COM initialization, activation, interface
pointers, groups, item handles, and cleanup. Frontend goroutines submit work
through a bounded command queue. Each live subscription has one release slot.
The DA thread checks release requests between commands, so a full command
queue cannot prevent teardown. Once requested, release continues if the
caller stops waiting.

The DA thread pumps Windows messages during sustained command work. Each
queued-message pass is bounded so command and release handling can resume.
The existing Windows wait observes messages left in the queue after a pass.
[Windows message wait](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-msgwaitformultipleobjectsex)

DA 2.x Browse uses a mutable position, so each operation resets and traverses
its path on that thread. Read and Write use registered handles. The bounded
handle cache contains protocol metadata scoped to a connection generation,
not process-value history.

When a Read or Write item returns `OPC_E_INVALIDHANDLE`, the runtime drops
that item's matching registration and returns the exact HRESULT. A later
explicit request can register the same ItemID again.

COM calls keep Go input buffers and output addresses stable while a
reentrant callback runs. Setup, Browse, and property calls place Go
pointer arguments on the heap at the syscall boundary. AddItems, Read,
and Write pin their buffers, and the Browse and registration enumerators
reuse pinned output slots across calls.

Frontend cancellation does not safely interrupt an in-flight COM call. A call
may complete after the client stops waiting. A permanently blocked call causes
degraded state and fail-fast behavior; recovery requires process restart.

When the DA thread finishes stopping, callers awaiting Browse, Read, Write,
or property responses receive any result already published by the thread.
A request that stopped before dispatch returns `RUNTIME_UNAVAILABLE`.

A Subscribe caller also receives an already published setup failure when
the DA thread stops.

Starting a connection attempt and publishing its successful result both
check the runtime state under the status lock. Shutdown and watchdog
degradation prevent an attempt from publishing connected capabilities.
Completed shutdown retains the stopped state.

Shutdown prevents new command admission and stops the DA thread from
dispatching queued source operations. An operation already dispatched can
publish its outcome. When the DA thread finishes cleanup, it discards any
queued commands and reports an empty queue.

The DA thread closes its Windows wake event before notifying callers that
it has stopped. A lock orders event signaling with handle retirement, so
a delayed signal can proceed to the caller's regular completion wait.
[Windows event signaling](https://learn.microsoft.com/en-us/windows/win32/api/synchapi/nf-synchapi-setevent) · [Handle closure](https://learn.microsoft.com/en-us/windows/win32/api/handleapi/nf-handleapi-closehandle)

## Data contract

Preserve exact ItemID, actual and canonical VARTYPE, raw 16-bit Quality,
source timestamp presence, HRESULT, and access rights. Batch results retain
request order and per-item failures.

No source timestamp is invented. Disconnect returns an explicit failure rather
than an old last-good value. Process values, including Write values, are not
logged by default.

HTTP and MCP encode 64-bit integers as decimal strings, non-finite floats by
explicit names, and arrays with types, dimensions, lower bounds, and lengths.
gRPC uses typed protobuf fields. UA documents its standard mappings and losses,
including vendor Quality bits and rejection of nonzero array lower bounds.
UA array Writes and ordinary-item array rank metadata remain limited; see the
[array contract](frontend/opcua/data-access.md#arrays).

Write is disabled by default, value-only, and strictly typed. The adapter does
not retry, replay, or promise rollback. A timeout does not prove that the source
did not apply the Write.

## Subscriptions

One DA subscription is one group advised through `IOPCDataCallback`. Callbacks
do not block. The core retains at most one pending value per active item,
coalescing newer values rather than creating a notification history.

| Frontend | Delivery and ownership |
|---|---|
| HTTP | No Subscribe endpoint |
| gRPC | One stream owns one group; transport flow control supplies backpressure |
| OPC UA | One Subscription maps to one group; Publish/retransmission follow the UA contract |
| MCP | A session creates a group, drains its coalesced set, and releases it explicitly or on session end |

When a DA operation reports a recognized disconnect, the runtime reports
`disconnected` and invalidates every subscription before COM cleanup begins.
Invalidation discards pending values. Reconnect advances the generation, and
each client must subscribe explicitly on the new connection. Slow consumers
continue to use their existing DA group while its connection is live.

Watchdog degradation and shutdown also invalidate the live subscription
handles and discard their pending values while the DA thread is occupied.
The DA thread remains responsible for releasing COM resources.

During teardown, the DA thread detaches the callback target before `Unadvise`
and releases the group and its COM interfaces. COM may still hold a reference
to the callback object. The registry keeps its pin alive until the last
`IUnknown::Release`, without retaining the retired subscription or its values.

## Operational boundary

Network frontends bind to loopback by default. There is no production TLS,
authentication, or RBAC platform. UA serves anonymous `SecurityPolicy None`
only. MCP adds no network listener and uses its host account's COM permissions.

Requests, batches, paths, strings, arrays, connections, concurrency, queues,
and protocol state have explicit bounds. Setup does not change COM/DCOM or
firewall policy. Services depend on the vendor accepting LocalService.

Consult [compatibility evidence](validation/compatibility.md) before making
deployment claims.

## Scope boundaries

This project is not a general industrial gateway. It does not provide:

- remote DCOM or remote server discovery;
- aggregation of multiple DA servers in one process;
- tag mapping, renaming, scaling, normalization, or a common asset model;
- process-value persistence or historical storage;
- automatic source selection, transparent resubscription, or last-good data;
- a plugin framework or non-DA source protocols;
- production authentication, authorization, TLS, or OPC UA security modes
  other than `None`.

These boundaries are part of the correctness model, not a feature backlog.
