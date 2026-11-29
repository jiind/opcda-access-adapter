# Guided setup and Windows Service

The explicit guided setup command turns the bounded local registration
inventory into one reviewed adapter configuration:

```powershell
.\opcda-access-adapter.exe setup
```

It asks for:

1. one locally registered OPC DA 2.0 source;
2. one frontend (`HTTP/JSON`, DA-native gRPC, OPC UA, or MCP stdio);
3. foreground, Windows Service, or save-only execution;
4. final confirmation.

A single detected source is still shown as a choice and is never selected
automatically. Setup records the selected class's exact CLSID. Candidate
enumeration does not activate or probe the vendor server.

## Safety defaults

- configuration: `opcda-access-adapter.json` in the current directory;
- HTTP listener: `127.0.0.1:8080`;
- gRPC listener: `127.0.0.1:50051` when gRPC is selected;
- OPC UA listener: `127.0.0.1:4840` when OPC UA is selected;
- typed value Write: disabled;
- Windows Service name: `OPCDAAccessAdapter`;
- service account: `NT AUTHORITY\LocalService`.

Change the reversible setup defaults explicitly when required:

```powershell
.\opcda-access-adapter.exe setup `
  --config C:\ProgramData\OPCDAAccessAdapter\line-a.json `
  --listen 127.0.0.1:18080 `
  --grpc-listen 127.0.0.1:50051 `
  --service-name OPCDAAccessAdapter_LineA
```

### Selecting OPC UA

OPC UA is the third choice. Setup labels it
`SecurityPolicy None; local interoperability only, not production ready`, and
the review screen repeats that the mode is None — no signing, no encryption,
anonymous users — before anything is written. ADR-0016 requires that language.

Five of its settings have **no default** and setup refuses without them, because
a server that published a guessed value would be unusable by a real client
rather than merely misconfigured:

```powershell
.\opcda-access-adapter.exe setup `
  --opcua-listen 127.0.0.1:4840 `
  --opcua-endpoint-url opc.tcp://host.example:4840/ `
  --opcua-application-uri urn:host.example:opcda-access-adapter `
  --opcua-namespace-uri urn:host.example:opcda-access-adapter:source `
  --opcua-security-policy-uri <from profiles.opcfoundation.org> `
  --opcua-transport-profile-uri <from profiles.opcfoundation.org>
```

| Flag | Default | Purpose |
|---|---:|---|
| `--opcua-listen` | `127.0.0.1:4840` | OPC UA bind address |
| `--opcua-endpoint-url` | *required* | `opc.tcp` endpoint URL published to clients |
| `--opcua-application-uri` | *required* | application identity, stable across restarts |
| `--opcua-namespace-uri` | *required* | this adapter's namespace, stable across restarts |
| `--opcua-security-policy-uri` | *required* | SecurityPolicy URI |
| `--opcua-transport-profile-uri` | *required* | transport profile URI |
| `--opcua-source-folder` | `Source` | folder name for the DA source |

The published URL requires a concrete hostname or IP address. Put IPv6
literals in square brackets. An explicit port must be between `1` and `65535`,
and a resource path is optional. The URL must be shorter than
4096 bytes. Choose an address reachable by the client. The bind address and
the advertised URL are configured separately.
[OPC UA TCP](https://reference.opcfoundation.org/specs/OPC-10000-6/7.2),
[client address](https://reference.opcfoundation.org/specs/OPC-10000-6/7.1.3),
[Hello message](https://reference.opcfoundation.org/specs/OPC-10000-6/7.1.2)

Choose distinct application and source namespace URIs. The adapter reserves
`http://opcfoundation.org/UA/` for standard nodes.
[OPC UA namespace table](https://reference.opcfoundation.org/specs/OPC-10000-5/6.3.1)

The two profile URIs are not defaulted because OPC 10000-7 does not list them:
its clause 1 points to the online database at
<https://profiles.opcfoundation.org/> instead. There is no pinned document to
check a transcription against, so the operator supplies them. The namespace URI
must stay stable across restarts — design §35.2 forbids treating a namespace
index as identity.

[`docs/frontend/opcua/README.md`](../frontend/opcua/README.md#configuration) documents the
equivalent environment variables for the no-argument startup path.

`--enable-write` is deliberately separate and visible in the confirmation.
The adapter still performs strict typed value-only Write with no automatic
retry, replay, or rollback.

Setup refuses to overwrite an existing file or replace an existing service.
To change a deployment, preserve the old file for rollback, uninstall the old
service if applicable, and create a newly reviewed configuration.

## Configuration contract

The generated file is versioned, bounded to 64 KiB, and contains configuration
only—never credentials, ItemIDs, process values, last-good values, or Browse
state.

```json
{
  "version": 3,
  "source": {
    "clsid": "{00000000-0000-0000-0000-000000000000}"
  },
  "frontend": {
    "type": "http",
    "httpListen": "127.0.0.1:8080"
  },
  "writeEnabled": false
}
```

For gRPC, the frontend object is instead:

```json
"frontend": {
  "type": "grpc",
  "grpcListen": "127.0.0.1:50051"
}
```

For OPC UA it carries the endpoint settings as well:

```json
"frontend": {
  "type": "opcua",
  "opcuaListen": "127.0.0.1:4840",
  "opcua": {
    "endpointUrl": "opc.tcp://host.example:4840/",
    "applicationUri": "urn:host.example:opcda-access-adapter",
    "namespaceUri": "urn:host.example:opcda-access-adapter:source",
    "securityPolicyUri": "...",
    "transportProfileUri": "...",
    "sourceFolderName": "Source"
  }
}
```

Setup writes **version 4**. Versions 1, 2 and 3 remain readable, so an installed
adapter keeps running after an upgrade. Each version keeps the selected
frontend unambiguous: an HTTP config has only `httpListen`, a gRPC config only
`grpcListen`, and an OPC UA config only `opcuaListen` plus its `opcua` object.
A file below version 3 that names the OPC UA frontend is refused rather than
half-understood, and a non-UA frontend may not carry OPC UA settings.

MCP is the fourth choice and stores `"frontend": {"type":"mcp"}`. It requires
version 4 and rejects other frontend addresses or UA settings. HTTP remains the
default. MCP setup saves configuration only; the MCP host launches the process
and owns stdio. Setup prints the executable and configuration paths as MCP
client launch settings. Windows Service installation is unsupported. See the
[MCP guide](../frontend/mcp/README.md).

Unknown or duplicate fields, multiple JSON values, unsupported versions,
invalid listener/bounds, and zero or multiple sources fail closed. Environment
variables are not merged into file-based execution, so a Windows Service runs
the exact file that was reviewed.

Configuration files use UTF-8 and may begin with a UTF-8 byte-order mark.
Malformed UTF-8 and unpaired surrogate escapes are rejected. Field names that
the JSON decoder treats as equal, such as `writeEnabled` and `WriteEnabled`,
count as duplicates in the same object.

Run a saved configuration in the current terminal:

```powershell
.\opcda-access-adapter.exe run --config .\opcda-access-adapter.json
```

The original environment-variable, no-argument startup remains supported for
automation.

## Windows Service lifecycle

The background option installs and starts a real SCM-managed service with
automatic boot startup. Equivalent explicit commands are:

```powershell
.\opcda-access-adapter.exe service install `
  --config C:\ProgramData\OPCDAAccessAdapter\line-a.json `
  --name OPCDAAccessAdapter_LineA

Get-Service OPCDAAccessAdapter_LineA
Invoke-RestMethod http://127.0.0.1:18080/v1/status

.\opcda-access-adapter.exe service uninstall `
  --name OPCDAAccessAdapter_LineA
```

Install and uninstall require an elevated terminal. The service uses
LocalService rather than LocalSystem and stores no password. Lifecycle,
configuration-load, listener, DA connection, and shutdown events go to the
Windows Application Event Log under the configured service name. Foreground
network frontends report DA connection changes on stderr. The listener can start
while the adapter is still connecting to the DA server. Check for the separate
source connected or disconnected message. Repeated identical reconnect errors
produce one warning until the state or error changes. The warning carries the
operation and HRESULT when available. Process values are never logged.
If Windows rejects an Event Log write, the running service retries the listener
record and the latest connection state on its next status check.
The same DA diagnostic remains available in HTTP `/v1/status` and gRPC
`OPCDAAccess.Status`.

Use port `0` to let Windows choose a port at each startup. Guided setup saves
the configured `:0`. Both setup and `service install` print the assigned HTTP
or gRPC endpoint once the service's listener-started event is visible. If the
installer cannot read that event, check it under the service name in the
Windows Application Event Log. OPC UA publishes its explicitly configured
endpoint URL.

If Windows refuses the listener bind because an address is occupied, denied,
or unavailable, the installer shows the configured frontend and address,
the Windows error, and the Application Event Log source to check. The installer
removes the attempted service and Event Log source registrations. The
Application Event Log retains the startup event under the selected service
name. Guided setup keeps the saved configuration file. After resolving the
bind error, use `service install` with that file and service name to retry.

The SCM command records absolute executable and configuration paths. Put both
in a stable location readable by LocalService before installing, and do not
move them while the service exists.

## COM/DCOM identity caveat

Foreground execution uses the interactive user's identity. Background service
execution uses LocalService, so a vendor server can allow the former and deny
the latter. Setup does not change AppID LaunchPermission, AccessPermission,
RunAs, machine-wide DCOM policy, firewall state, or vendor registration.

If the HTTP status reports a COM activation/access failure, use the exact
HRESULT and operation together with [Windows COM security and
permissions](windows-security.md). Do not weaken machine-wide DCOM defaults.
Some vendor servers require an interactive desktop or a vendor-supported
service identity and may be unsuitable for LocalService operation.

## Scope

Each configuration and service still owns exactly one local OPC DA source.
Different service names can operate independent adapter processes, but there
is no aggregation, shared routing, automatic source selection, remote DCOM,
or remote discovery. See [ADR-0011](../design/adr/0011-guided-setup-and-windows-service.md)
and [ADR-0012](../design/adr/0012-grpc-da-native-frontend.md).
