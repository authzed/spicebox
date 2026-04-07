---
name: kubectl
triggers:
  - kubectl
  - kubernetes
  - k8s
description: Kubernetes CLI for cluster management
---

## Prerequisites

All kubectl operations require read access to `~/.kube/config` (or the path in `$KUBECONFIG` if set) for cluster credentials and connection configuration.

## Operations

### Read-only operations
Commands: `kubectl get`, `kubectl describe`, `kubectl logs`, `kubectl top`, `kubectl explain`, `kubectl api-resources`, `kubectl api-versions`, `kubectl cluster-info`, `kubectl config view`, `kubectl config get-contexts`, `kubectl config current-context`

No additional file or network access needed beyond prerequisites.

### Resource modification
Commands: `kubectl apply`, `kubectl create`, `kubectl delete`, `kubectl patch`, `kubectl edit`, `kubectl scale`, `kubectl rollout`, `kubectl label`, `kubectl annotate`, `kubectl taint`

Often reads YAML/JSON manifest files from the working directory or a specified path. Grant read access to the working directory if manifests will be applied.

### Port forwarding and proxying
Commands: `kubectl port-forward`, `kubectl proxy`

Requires network access to the cluster API server. Binds local ports.

### Exec and file operations
Commands: `kubectl exec`, `kubectl cp`

`kubectl exec` runs commands inside pods. `kubectl cp` copies files between local filesystem and pods — grant read/write access to the relevant local paths.

### Context and config management
Commands: `kubectl config set-context`, `kubectl config use-context`, `kubectl config set-cluster`, `kubectl config set-credentials`

Requires write access to `~/.kube/config`.
