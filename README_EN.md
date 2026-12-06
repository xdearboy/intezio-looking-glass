# Intezio Looking Glass (Leaked / Open Source)

A modern, high-performance, and adaptive Looking Glass tool for network diagnostics, routing analysis, and real-time bandwidth measurement.

![Looking Glass Interface Screenshot](public/screenshot.png)

---

> [!WARNING]
> **Reason for publication (Leak)**
> This project is being published as open-source because the owner of the **Intezio** and **1cent** hosting projects (IP Yakovlev Denis Alexandrovich) refused to pay for the development of this Looking Glass tool, as well as the completed user technical support work.
> The source code is released "as is" for the benefit of the community.

---

## Architecture and Components

The project consists of three main parts designed to work in a distributed network:

1. **Frontend (Vite + React + TypeScript)**:
   * Interface in the brand style with a dark theme.
   * Full internationalization (i18n) support — the interface is translated into **30 languages** (including Esperanto, Interslavic, Latin, Kazakh with meme Easter eggs, etc.).
   * HTTP-RTT ping measurement with TCP/TLS connection warm-up to minimize errors.
   * Smooth micro-animations based on `framer-motion`.

2. **Proxy (Go)**:
   * Coordinates requests from the frontend to regional diagnostic nodes (agents).
   * Proxies Server-Sent Events (SSE) streams of network command output.
   * Serves test files of various sizes for speed tests (100MB, 1GB, 10GB).
   * Detects client IP address and manages localization cookies.

3. **Agent (Go)**:
   * Installed directly on diagnostic servers in various data centers.
   * Securely runs diagnostic utilities (`ping`, `traceroute`, `mtr`, `whois`) with input argument validation to prevent RCE (Remote Code Execution) through shell character injection.
   * Includes a built-in `iperf3` server for bandwidth measurement.
   * Transmits command execution results to the client in streaming mode via Server-Sent Events.

---

## How It Works and Request Lifecycle

The tool operates on a distributed scheme with real-time data streaming:

```mermaid
sequenceDiagram
    participant F as Frontend (Browser)
    participant P as Go Proxy
    participant A as Go Agent (Node)
    
    F->>P: POST /api/execute {command, target, node}
    P->>P: Look up node address and Bearer token
    P->>A: POST /execute {command, target} + Auth Header
    A->>A: Validate target (RCE protection)
    A->>A: Launch process (exec.Command)
    loop Line-by-line output
        A->>P: SSE Event: output (stdout data)
        P->>F: Forward SSE stream to browser
    end
    A->>P: SSE Event: done {exit_code}
    P->>F: Forward completion status
```

### Request execution steps:
1. **Initiation**: The user enters a target (IP or domain), selects a command (e.g., `ping`), a diagnostic server (e.g., Germany), and starts the check.
2. **Request to Proxy**: The frontend sends a `POST` request to the single proxy server `/api/execute`. The proxy looks up the selected node's settings in `NODES_CONFIG`, including its internal/external URL and authorization token (`AGENT_SECRET`).
3. **Request to Agent**: The proxy makes an authorized `POST` request to the selected agent with the `Authorization: Bearer <secret>` header.
4. **Validation and Security**: The agent accepts the request, checks the target for shell special characters (protection against command injection and RCE), and validates its format (IPv4 or FQDN domain).
5. **Execution and Streaming (SSE)**: The agent launches a system utility (e.g., `ping -c 4 -i 0.2 <target>`) via `exec.CommandContext`. The command is cancelled when the client disconnects or after 5 minutes. The output stream (`stdout`) is read line by line and immediately sent to the proxy server in **Server-Sent Events (SSE)** format.
6. **UI Display**: The proxy forwards this chunked stream to the browser without buffering (`X-Accel-Buffering: no`). The frontend appends lines to the terminal window on the fly, creating an interactive output effect.
7. **Completion**: When the system command finishes, the agent sends a `done` event with the process exit code and closes the stream.

The public `/testfile` endpoint limits concurrent downloads per agent instance (`TESTFILE_CONCURRENCY`, default `2`). The proxy `/api/testfile` endpoint also limits concurrent downloads per IP (`TESTFILE_CONCURRENCY_PER_IP`, default `2`). Requests above either limit receive `429` and `Retry-After`.

---

## Setup and Running

### 1. Local Frontend Development
Make sure you have [Bun](https://bun.sh/) installed.

```bash
# Install dependencies
bun install

# Start dev server (frontend will be available at http://localhost:5173)
bun dev

# Build static assets for production
bun run build
```

### 2. Running the Proxy
The proxy requires the environment variables `PORT` and `NODES_CONFIG` (JSON node configuration). `EXECUTE_RATE_PER_MIN` limits executions per IP per minute (default `20`), and `EXECUTE_CONCURRENCY_PER_IP` limits concurrent executions (default `3`). Limits apply per proxy instance. By default, the proxy does not trust `X-Forwarded-For` and uses `X-Real-IP` or the connection address. Set `TRUST_X_FORWARDED_FOR=true` only behind a trusted ingress/reverse proxy that appends the real client IP as the last header value; the Kubernetes template enables this mode for HAProxy.

```bash
cd proxy
export PORT=8080
export NODES_CONFIG='[{"id":"de","name":"Germany","url":"http://localhost:8081","secret":"your-agent-secret"}]'
go run main.go
```

### 3. Running the Agent
The agent requires diagnostic utilities in the system (`ping`, `traceroute`, `mtr`, `whois`, `iperf3`) and the `AGENT_SECRET` environment variable.

```bash
cd agent
export AGENT_PORT=8081
export AGENT_SECRET="your-agent-secret"
go run main.go
```

---

## Kubernetes Deployment

The `infra/k8s` directory contains ready-to-use manifest templates for deploying the project in a cluster:
* `looking-glass.yaml` — frontend deployment and HPA.
* `proxy.yaml` — proxy server deployment and secret with the node list.
* `agent-ingress.yaml` — Ingress settings for routing requests to agents.
* `agent/` — agent manifests for deployment to specific worker nodes using `nodeSelector` (Germany, Estonia, Netherlands, Poland).

## Run without Kubernetes

For a single-host deployment, install Docker with Compose. Copy `.env.example` to `.env`, set a long random `AGENT_SECRET`, then run:

```bash
cp .env.example .env
docker compose up --build -d
```

The UI will be available at `http://localhost:8080` (change the port with `HTTP_PORT`). Compose starts the frontend, proxy, and one agent; the proxy maps it to node `de`, and the UI only shows enabled nodes. In the example, `de` points to the local agent; its health check, testfile, and iperf are available through published ports. Forwarded-IP trust is disabled by default; set `TRUST_X_FORWARDED_FOR=true` in `.env` when running behind a trusted reverse proxy.

To add nodes, list their IDs in `VITE_NODE_IDS` separated by commas (`de,ee,nl,pl`), set `VITE_LG_<ID>_URL` and `VITE_LG_<ID>_IP` for each one, and add the matching agent URLs and secrets to `NODES_CONFIG` for `looking-glass-proxy` in `compose.yaml`. For Estonia, for example, use `VITE_LG_EE_URL`, `VITE_LG_EE_IP`, and node ID `ee`. `VITE_*` addresses are embedded in the frontend at build time, so run `docker compose up --build -d` after changing them. For a public HTTPS site, use HTTPS node URLs and route their domains through a TLS reverse proxy to the agents. Agent ports bind to loopback by default; for a separate reverse-proxy container, configure the Compose network or `AGENT_BIND_ADDRESS` and restrict port access with a firewall. Stop the stack with `docker compose down`.

---

## License (Non-Intezio Public License)

The source code of this project is distributed under the following terms:

1. Free use, copying, modification, merging, publishing, distribution, sublicensing, and/or selling of copies of this software is permitted by any person.
2. **Exception**: Any use of this software (including its parts, modified versions, or derivative products) is **strictly prohibited** for:
   * Hosting projects **Intezio** and **1cent** (including Intezio Worldwide Limited, IP Yakovlev Denis Alexandrovich, as well as any other affiliated brands, projects, subsidiaries, and legal entities of the owner).
3. This software is provided "as is", without any warranties.
