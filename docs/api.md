# WhatBreaks REST & Probe API Specification

This document provides a verified reference for all HTTP endpoints exposed by the WhatBreaks Go Platform API (Port `8080`) and Health Probe Server (Port `8081`).

---

## 1. General Conventions

### Ports & Base URLs
- **Platform REST API**: `http://127.0.0.1:8080`
- **Controller Health Probes**: `http://127.0.0.1:8081`

### Common Request Headers
| Header | Type | Description | Required |
| :--- | :--- | :--- | :--- |
| `Content-Type` | string | Must be `application/json` for POST/PUT/PATCH bodies. | Yes (for POST) |
| `X-Workspace-ID`| UUID | Tenant UUID. Defaults to `00000000-0000-0000-0000-000000000001` in local mode. | Conditional |
| `X-CSRF-Token` | string | CSRF token obtained from `GET /api/csrf-token`. | Required on mutating POSTs |

### Standard Error Response Format
All error responses adhere to the standard JSON structure:
```json
{
  "error": "Human readable error description",
  "code": "MACHINE_READABLE_ERROR_CODE"
}
```

---

## 2. Health & Probe Endpoints

### `GET /health` (or `GET /`)
- **Port**: `8080`
- **Purpose**: General API server liveness and PostgreSQL database ping check.
- **Headers**: None required.
- **Response `200 OK`**:
```json
{
  "status": "healthy",
  "environment": "development",
  "uptime": 128.45
}
```

---

### `GET /readyz`
- **Port**: `8081`
- **Purpose**: Kubernetes readiness probe endpoint.
- **Response `200 OK`**:
```json
{
  "status": "ready"
}
```
- **Response `503 Service Unavailable`**:
```json
{
  "status": "not_ready"
}
```

---

### `GET /healthz`
- **Port**: `8081`
- **Purpose**: Kubernetes liveness probe endpoint.
- **Response `200 OK`**:
```json
{
  "status": "ok"
}
```

---

## 3. Authentication & Security Endpoints

### `GET /api/csrf-token` (or `GET /api/v1/csrf`)
- **Port**: `8080`
- **Purpose**: Issues a CSRF token and sets the HTTP-only session cookie.
- **Headers**: None required.
- **Response `200 OK`**:
```json
{
  "csrfToken": "18f92110c73e04746ef323b7..."
}
```
*Sets cookie: `_wb_csrf=<encrypted_session_payload>; Path=/; SameSite=Lax; HttpOnly`*

---

## 4. Resource & Topology Endpoints

### `GET /api/v1/resources`
- **Port**: `8080`
- **Purpose**: Lists discovered infrastructure resources for a workspace with optional filtering.
- **Query Parameters**:
  - `workspace_id` *(optional)*: Workspace UUID (defaults to configured local workspace).
  - `type` / `resource_type` *(optional)*: Case-insensitive filter (e.g. `service`, `deployment`, `pod`).
  - `cluster` *(optional)*: Filter by cluster name (e.g. `k3d-license-service`).
  - `search` *(optional)*: Substring search across `provider_id`.
- **Response `200 OK`**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "total": 2,
  "clusters": [
    "k3d-license-service"
  ],
  "resources": [
    {
      "provider": "kubernetes",
      "resource_type": "service",
      "provider_id": "k3d-license-service/default/order-service",
      "first_observed_at": "2026-10-18T10:00:00Z",
      "last_observed_at": "2026-10-18T10:05:00Z"
    },
    {
      "provider": "kubernetes",
      "resource_type": "deployment",
      "provider_id": "k3d-license-service/default/order-deployment",
      "first_observed_at": "2026-10-18T10:00:00Z",
      "last_observed_at": "2026-10-18T10:05:00Z"
    }
  ]
}
```

---

### `GET /api/v1/resources/detail`
- **Port**: `8080`
- **Purpose**: Returns detailed metadata and connected incoming/outgoing relationships for a specific resource.
- **Query Parameters**:
  - `workspace_id` *(optional)*: Workspace UUID.
  - `provider` *(required)*: e.g. `kubernetes`.
  - `resource_type` *(required)*: e.g. `service`.
  - `provider_id` *(required)*: Canonical identifier (e.g. `k3d-license-service/default/order-service`).
- **Response `200 OK`**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "resource": {
    "provider": "kubernetes",
    "resource_type": "service",
    "provider_id": "k3d-license-service/default/order-service",
    "first_observed_at": "2026-10-18T10:00:00Z",
    "last_observed_at": "2026-10-18T10:05:00Z"
  },
  "relationships": [
    {
      "source": {
        "provider": "kubernetes",
        "resource_type": "ingress",
        "provider_id": "k3d-license-service/default/order-ingress"
      },
      "target": {
        "provider": "kubernetes",
        "resource_type": "service",
        "provider_id": "k3d-license-service/default/order-service"
      },
      "kind": "ROUTES_TO",
      "category": "TRAFFIC",
      "direction": "INCOMING",
      "peer": {
        "provider": "kubernetes",
        "resource_type": "ingress",
        "provider_id": "k3d-license-service/default/order-ingress"
      },
      "evidence_ids": [
        "13b839bb-1324-4f2b-871d-55734a6e87f1"
      ],
      "first_observed_at": "2026-10-18T10:00:00Z",
      "last_observed_at": "2026-10-18T10:05:00Z"
    }
  ]
}
```

---

### `GET /api/v1/resources/versions`

Looks up declared version evidence for a Kubernetes Deployment in the authorized workspace. Supply
`provider=kubernetes`, `resource_type=deployment`, and `provider_id=<cluster>/<namespace>/<name>`.
Workspace selection follows the resource detail endpoint. A Deployment missing from the workspace
inventory returns `404`, including when historical evidence still exists for that identity.

The response includes `current` when the latest discovery configuration establishes an unambiguous
explicit dotted-numeric image tag, and `reason` when discovery cannot establish one. The `observed`
array contains distinct other supported tags for the exact same recorded image repository, newest
observation first. The lookup reads at most 20 configuration observations dating from the current
inventory entry. New collector observations retain fractional seconds. Evidence that predates
authoritative cluster sampling stays in history. A legacy whole-second observation whose second
contains a fractional sampling start also stays in history because its timestamp cannot establish
freshness. These tags describe image references declared in discovery evidence.

The separate `catalog` object describes optional tag metadata for the exact repository in the
current declaration. The repository comes from discovery. The endpoint has no repository URL
parameter. The default is `not_configured` with an empty `tags` array. An injected source reports
`available` even when it returns zero tags. A missing current declaration, source failure, or
timeout yields `unavailable` for an injected source. The metadata lookup has a one-second deadline
and reads at most 100 tags. Declared history is returned independently.

```json
{
  "current": "16.4",
  "observed": ["16.2", "15.9"],
  "catalog": { "status": "not_configured", "tags": [] }
}
```

---

### `GET /api/v1/dependencies`
- **Port**: `8080`
- **Purpose**: Lists all active directed semantic relationships in the workspace graph.
- **Query Parameters**:
  - `workspace_id` *(optional)*: Workspace UUID.
  - `cluster` *(optional)*: Filter relationships where source or target belongs to the cluster.
- **Response `200 OK`**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "total": 1,
  "relationships": [
    {
      "source": {
        "provider": "kubernetes",
        "resource_type": "deployment",
        "provider_id": "k3d-license-service/default/order-deployment"
      },
      "target": {
        "provider": "kubernetes",
        "resource_type": "replicaset",
        "provider_id": "k3d-license-service/default/order-deployment-55d6797"
      },
      "kind": "OWNS",
      "category": "OWNERSHIP",
      "first_observed_at": "2026-10-18T10:00:00Z",
      "last_observed_at": "2026-10-18T10:05:00Z"
    }
  ]
}
```

---

### `GET /api/v1/clusters`
- **Port**: `8080`
- **Purpose**: Lists all discovered Kubernetes clusters in the workspace, along with reachability status and resource counts.
- **Response `200 OK`**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "active_cluster": "k3d-license-service",
  "configured": true,
  "connected": true,
  "status": "connected_with_resources",
  "clusters": [
    {
      "name": "k3d-license-service",
      "active": true,
      "connected": true,
      "status": "connected_with_resources",
      "resource_count": 32,
      "has_synced": true,
      "last_synced_at": "2026-10-18T10:05:00Z"
    }
  ]
}
```

---

## 5. Discovery & Impact Analysis Endpoints

### `POST /api/v1/discovery/sync`
- **Port**: `8080`
- **Purpose**: Triggers an on-demand discovery sweep against the configured Kubernetes cluster.
- **Headers**:
  - `Content-Type: application/json`
  - `X-CSRF-Token: <token>`
  - `X-Workspace-ID: <workspace-uuid>`
- **Response `200 OK`**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "status": "COMPLETED",
  "evidence_count": 78,
  "resources_created": 24,
  "resources_updated": 0,
  "resources_total": 24,
  "relationships_created": 36,
  "relationships_total": 36,
  "conflicts_count": 0,
  "duration_ms": 285
}
```

---

### `POST /api/v1/impact`
- **Port**: `8080`
- **Purpose**: Evaluates candidate blast radius and returns structured, explainable impact facts.
- **Headers**:
  - `Content-Type: application/json`
  - `X-CSRF-Token: <token>`
  - `X-Workspace-ID: <workspace-uuid>`
- **Request Body**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "target": {
    "provider": "kubernetes",
    "resource_type": "service",
    "provider_id": "k3d-license-service/default/order-service"
  },
  "direction": "incoming",
  "max_depth": 3,
  "proposed_change": {
    "change_type": "DELETE",
    "details": "decommissioning service"
  },
  "version_transition": {
    "component": "postgresql",
    "from_version": "15.8",
    "to_version": "16.1"
  }
}
```

The optional `version_transition` asks the engine for compatibility evidence for one component. A missing or blank `scheme` defaults to `dotted`, the scheme used by the bundled knowledge packs. Empty versions indicate an unknown version.

- **Response `200 OK`**:
```json
{
  "target": {
    "provider": "kubernetes",
    "resource_type": "service",
    "provider_id": "k3d-license-service/default/order-service"
  },
  "summary": {
    "impacted_count": 2,
    "direct_count": 1,
    "indirect_count": 1,
    "max_depth": 2
  },
  "impacted_resources": [
    {
      "resource": {
        "provider": "kubernetes",
        "resource_type": "ingress",
        "provider_id": "k3d-license-service/default/order-ingress"
      },
      "depth": 1,
      "impact_type": "ROUTING_FAILURE",
      "impact_reason": "direct routing target will be deleted"
    },
    {
      "resource": {
        "provider": "kubernetes",
        "resource_type": "service",
        "provider_id": "k3d-license-service/default/gateway-service"
      },
      "depth": 2,
      "impact_type": "UPSTREAM_CALLER",
      "impact_reason": "transitively routes to impacted ingress"
    }
  ],
  "relationships": [
    {
      "relationship": {
        "source": {
          "provider": "kubernetes",
          "resource_type": "ingress",
          "provider_id": "k3d-license-service/default/order-ingress"
        },
        "target": {
          "provider": "kubernetes",
          "resource_type": "service",
          "provider_id": "k3d-license-service/default/order-service"
        },
        "kind": "ROUTES_TO",
        "category": "TRAFFIC"
      },
      "state": "ACTIVE",
      "evidence_ids": [
        "13b839bb-1324-4f2b-871d-55734a6e87f1"
      ]
    }
  ],
  "paths": [
    {
      "resources": [
        {
          "provider": "kubernetes",
          "resource_type": "service",
          "provider_id": "k3d-license-service/default/order-service"
        },
        {
          "provider": "kubernetes",
          "resource_type": "ingress",
          "provider_id": "k3d-license-service/default/order-ingress"
        }
      ],
      "relationships": [
        {
          "source": {
            "provider": "kubernetes",
            "resource_type": "ingress",
            "provider_id": "k3d-license-service/default/order-ingress"
          },
          "target": {
            "provider": "kubernetes",
            "resource_type": "service",
            "provider_id": "k3d-license-service/default/order-service"
          },
          "kind": "ROUTES_TO",
          "category": "TRAFFIC"
        }
      ]
    }
  ],
  "evidence": [
    {
      "id": "13b839bb-1324-4f2b-871d-55734a6e87f1",
      "source": {
        "provider": "kubernetes",
        "collector": "k8s-runtime"
      },
      "observed_at": "2026-10-18T10:00:00Z",
      "observation_type": "RESOURCE_REFERENCE"
    }
  ],
  "change_assessment": {
    "change_type": "DELETE",
    "impact_nature": "SERVICE_DISRUPTION",
    "assumptions": [
      "Assumes direct and transitive callers rely on active service reachability"
    ],
    "limitations": [
      "External clients outside the monitored cluster are not observed"
    ]
  },
  "completeness": {
    "is_complete": true,
    "status": "COMPLETE"
  },
  "compatibility": {
    "status": "FINDINGS_FOUND",
    "findings": [
      {
        "component": "postgresql",
        "effect": "BREAKING",
        "claim": "PostgreSQL 16 removes the promote_trigger_file server setting. Operators who use a trigger file for standby promotion must change that workflow before upgrading.",
        "source": {
          "url": "https://www.postgresql.org/docs/16/release-16.html#RELEASE-16-MIGRATION",
          "title": "PostgreSQL 16 release notes, migration to version 16",
          "reviewed_on": "2026-12-01",
          "content_hash": "sha256:6fad06aa02abb6fad9d3cc420416fe156b8cd0a31c34a5f06c057740e4f266eb",
          "authority": "OFFICIAL"
        }
      }
    ],
    "reasons": []
  }
}
```

`compatibility` is omitted when the engine returns no assessment, including when no transition is supplied. It is separate from the resource impact summary and paths. `NO_PACK_FOR_COMPONENT` means no data is available for the component. `NO_FINDINGS` means a pack exists but returned no applicable claims for the transition. Both can include reasons and an empty findings array.

For a supported component, `compatibility.upgrade_risk_report` includes a plain-text report with the versions, compatibility evidence and validation guidance. The newer `compatibility.upgrade_risk` object exposes `severity`, `confidence`, `affected_resource_paths`, and `dependency_completeness` when traversal runs. Affected resource paths are possible incoming dependents of the selected resource within `max_depth`. Use the paths to locate dependents in the observed graph, then validate which ones use the affected behavior.

The project severity rubric rates the available evidence and topology:

- `LOW` for verified non-breaking findings only. This rating covers the matched findings.
- `MEDIUM` for verified breaking evidence with direct dependents and a complete traversal.
- `HIGH` for verified breaking evidence with indirect dependents and a complete traversal.
- `UNKNOWN` if confidence is insufficient or the topology cannot support a breaking-impact rating. `CRITICAL` is reserved for a future rubric with resource criticality data.

Confidence reflects the existing evidence assessment (`VERIFIED`, `INFERRED`, `CONFLICTING`, or `UNKNOWN`). The legacy text remains available in field 4. The report fields apply to version-transition requests for supported components.

---

## 6. System Diagnostics & Recovery Endpoints

### `GET /api/v1/system/health`
- **Port**: `8080`
- **Purpose**: Returns health status and details for API, Database, Core Engine, and Collector.
- **Response `200 OK`**:
```json
{
  "status": "healthy",
  "timestamp": "2026-10-18T10:15:30.123456789Z",
  "uptime": 930.2,
  "environment": "development",
  "components": {
    "api": {
      "status": "healthy",
      "details": {
        "port": 8080,
        "version": "0.1.0-dev"
      }
    },
    "database": {
      "status": "healthy",
      "details": {
        "connected": true,
        "database": "whatbreaks",
        "host": "localhost",
        "port": 5432
      }
    },
    "core_engine": {
      "status": "healthy",
      "details": {
        "connected": true,
        "transport": "grpc (127.0.0.1:50051)"
      }
    },
    "collector": {
      "status": "healthy",
      "details": {
        "alive": true,
        "ready": true,
        "connected": true,
        "cluster_id": "k3d-license-service",
        "collection_status": "synced",
        "has_synced": true
      }
    }
  }
}
```

---

### `GET /api/v1/system/diagnose`
- **Port**: `8080`
- **Purpose**: Runs automated read-only verification checks across system components.
- **Query Parameters**:
  - `workspace_id` *(optional)*: Workspace UUID.
  - `component` *(optional)*: Target specific component (`collector`, `database`, `core_engine`, `api`).
- **Response `200 OK`**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "timestamp": "2026-10-18T10:16:00.123456789Z",
  "component": "collector",
  "results": {
    "collector": {
      "component": "collector",
      "status": "healthy",
      "timestamp": "2026-10-18T10:16:00.123456789Z",
      "steps": [
        {
          "name": "Kubernetes API Reachability (/version)",
          "status": "ok",
          "message": "Connected (v1.28.2+k3s1, platform: linux/arm64)",
          "duration_ms": 12,
          "details": {
            "base_url": "http://127.0.0.1:8001",
            "status_code": 200,
            "version": "v1.28.2+k3s1"
          }
        },
        {
          "name": "Readiness Probe Check (/readyz)",
          "status": "ok",
          "message": "Kubernetes API server reports healthy readiness (readyz OK)",
          "duration_ms": 8,
          "details": {
            "status_code": 200
          }
        }
      ],
      "analysis": {
        "probable_cause": "Component verified healthy; all diagnostic steps passed successfully.",
        "confidence": "HIGH",
        "category": "NONE",
        "supporting_evidence": [
          "Step 1 'Kubernetes API Reachability (/version)' returned ok",
          "Step 2 'Readiness Probe Check (/readyz)' returned ok"
        ],
        "recommended_action": "No remediation required. Collector is connected and operational.",
        "fix_type": "NONE",
        "fix_available": false,
        "mutating": false
      }
    }
  }
}
```

---

### `POST /api/v1/system/recover`
- **Port**: `8080`
- **Purpose**: Executes a safe, guided recovery action on a degraded component.
- **Headers**:
  - `Content-Type: application/json`
  - `X-CSRF-Token: <token>`
  - `X-Workspace-ID: <workspace-uuid>`
- **Request Body**:
```json
{
  "component": "collector",
  "action": "retry_probe",
  "confirmed": true
}
```
*Supported Actions by Component:*
- `collector`: `retry_probe`, `restart_collector` *(requires `"confirmed": true`)*, `sync_discovery`.
- `database`: `reconnect`, `retry_probe`.
- `core_engine`: `retry_connection`, `retry_probe`.

- **Response `200 OK`**:
```json
{
  "workspace_id": "00000000-0000-0000-0000-000000000001",
  "component": "collector",
  "action": "retry_probe",
  "status": "recovered",
  "verified_healthy": true,
  "message": "Collector verified cluster reachability and is now healthy.",
  "duration_ms": 25,
  "health": {
    "status": "healthy"
  }
}
```
