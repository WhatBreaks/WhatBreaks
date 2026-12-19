package k8s

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	corev1 "github.com/aaradhychinche-alt/WhatBreaks/gen/go/wb/core/v1"
)

// Standard Observation Types matching WhatBreaks Core Engine
const (
	ObservationConfiguration      = "CONFIGURATION"
	ObservationRuntimeConnection  = "RUNTIME_CONNECTION"
	ObservationResourceReference  = "RESOURCE_REFERENCE"
	ObservationOwnershipReference = "OWNERSHIP_REFERENCE"
	ObservationNetwork            = "NETWORK_OBSERVATION"
)

// GenerateEvidenceID creates a UUIDv4 string.
func GenerateEvidenceID() string {
	var uuid [16]byte
	_, _ = rand.Read(uuid[:])
	uuid[6] = (uuid[6] & 0x0f) | 0x40 // Version 4
	uuid[8] = (uuid[8] & 0x3f) | 0x80 // Variant RFC4122
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16])
}

// DeterministicEvidenceID creates a reproducible UUIDv4-formatted ID based on seed components.
func DeterministicEvidenceID(parts ...string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%v", parts)))
	var uuid [16]byte
	copy(uuid[:], sum[:16])
	uuid[6] = (uuid[6] & 0x0f) | 0x40 // Version 4
	uuid[8] = (uuid[8] & 0x3f) | 0x80 // Variant RFC4122
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16])
}

// ---------------------------------------------------------------------------
// Normalizer transforms raw Kubernetes API objects into WhatBreaks Evidence
// ---------------------------------------------------------------------------

type Normalizer struct {
	clusterID   string
	workspaceID string
	collectorID string
	now         func() time.Time
}

// NewNormalizer constructs a Normalizer.
func NewNormalizer(clusterID, workspaceID, collectorID string) *Normalizer {
	if collectorID == "" {
		collectorID = DefaultCollectorID
	}
	return &Normalizer{
		clusterID:   clusterID,
		workspaceID: workspaceID,
		collectorID: collectorID,
		now:         time.Now,
	}
}

func (n *Normalizer) observedAt() string {
	return n.now().UTC().Format(time.RFC3339Nano)
}

func (n *Normalizer) source() *corev1.EvidenceSource {
	return BuildSource(n.collectorID)
}

func (n *Normalizer) buildEvidence(
	obsType string,
	subject *corev1.ResourceIdentity,
	data any,
) *corev1.Evidence {
	dataBytes, _ := json.Marshal(data)
	return &corev1.Evidence{
		Id:              GenerateEvidenceID(),
		Source:          n.source(),
		ObservedAt:      n.observedAt(),
		ObservationType: obsType,
		Subject:         subject,
		Data:            dataBytes,
	}
}

// ---------------------------------------------------------------------------
// Resource Normalization Methods
// ---------------------------------------------------------------------------

// NormalizeNamespace produces evidence for a Namespace.
func (n *Normalizer) NormalizeNamespace(ns *Namespace) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeNamespace, "", ns.ObjectMeta.Name)
	data := map[string]any{
		"name":       ns.ObjectMeta.Name,
		"phase":      ns.Status.Phase,
		"labels":     ns.ObjectMeta.Labels,
		"cluster_id": n.clusterID,
	}
	return []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, data),
	}
}

// NormalizeNode produces evidence for a Node.
func (n *Normalizer) NormalizeNode(node *Node) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeNode, "", node.ObjectMeta.Name)
	data := map[string]any{
		"name":       node.ObjectMeta.Name,
		"addresses":  node.Status.Addresses,
		"labels":     node.ObjectMeta.Labels,
		"cluster_id": n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, data),
	}

	// Emit ResourceReference mapping for node IP addresses
	for _, addr := range node.Status.Addresses {
		if addr.Address != "" {
			refData := map[string]any{
				"address":        addr.Address,
				"address_type":   addr.Type,
				"reference_type": "node_address",
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	return evs
}

// NormalizeDeployment produces evidence for a Deployment.
func (n *Normalizer) NormalizeDeployment(dep *Deployment) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeDeployment, dep.ObjectMeta.Namespace, dep.ObjectMeta.Name)

	containerImages := make([]string, 0, len(dep.Spec.Template.Spec.Containers)+len(dep.Spec.Template.Spec.InitContainers))
	containerPorts := make([]map[string]any, 0)
	configMapRefs := make([]string, 0)
	secretRefs := make([]string, 0)

	inspectContainers := func(containers []Container) {
		for _, c := range containers {
			if c.Image != "" {
				containerImages = append(containerImages, c.Image)
			}
			for _, p := range c.Ports {
				containerPorts = append(containerPorts, map[string]any{
					"container": c.Name,
					"port":      p.ContainerPort,
					"protocol":  p.Protocol,
				})
			}
			for _, e := range c.Env {
				if e.ValueFrom != nil {
					if e.ValueFrom.ConfigMapKeyRef != nil && e.ValueFrom.ConfigMapKeyRef.Name != "" {
						configMapRefs = append(configMapRefs, e.ValueFrom.ConfigMapKeyRef.Name)
					}
					if e.ValueFrom.SecretKeyRef != nil && e.ValueFrom.SecretKeyRef.Name != "" {
						secretRefs = append(secretRefs, e.ValueFrom.SecretKeyRef.Name)
					}
				}
			}
			for _, ef := range c.EnvFrom {
				if ef.ConfigMapRef != nil && ef.ConfigMapRef.Name != "" {
					configMapRefs = append(configMapRefs, ef.ConfigMapRef.Name)
				}
				if ef.SecretRef != nil && ef.SecretRef.Name != "" {
					secretRefs = append(secretRefs, ef.SecretRef.Name)
				}
			}
		}
	}

	inspectContainers(dep.Spec.Template.Spec.Containers)
	inspectContainers(dep.Spec.Template.Spec.InitContainers)

	for _, v := range dep.Spec.Template.Spec.Volumes {
		if v.ConfigMap != nil && v.ConfigMap.Name != "" {
			configMapRefs = append(configMapRefs, v.ConfigMap.Name)
		}
		if v.Secret != nil && v.Secret.SecretName != "" {
			secretRefs = append(secretRefs, v.Secret.SecretName)
		}
		if v.Projected != nil {
			for _, s := range v.Projected.Sources {
				if s.ConfigMap != nil && s.ConfigMap.Name != "" {
					configMapRefs = append(configMapRefs, s.ConfigMap.Name)
				}
				if s.Secret != nil && s.Secret.Name != "" {
					secretRefs = append(secretRefs, s.Secret.Name)
				}
			}
		}
	}

	sa := dep.Spec.Template.Spec.ServiceAccountName
	if sa == "" {
		sa = dep.Spec.Template.Spec.ServiceAccount
	}

	configData := map[string]any{
		"replicas":        dep.Spec.Replicas,
		"selector":        dep.Spec.Selector.MatchLabels,
		"images":          containerImages,
		"ports":           containerPorts,
		"service_account": sa,
		"cluster_id":      n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, configData),
	}

	// Owner references
	for _, owner := range dep.ObjectMeta.OwnerReferences {
		ownerIdentity := BuildIdentity(n.clusterID, owner.Kind, dep.ObjectMeta.Namespace, owner.Name)
		ownerData := map[string]any{
			"owner":                ownerIdentity,
			"owner_kind":           owner.Kind,
			"owner_name":           owner.Name,
			"owner_uid":            owner.UID,
			"controller":           owner.Controller != nil && *owner.Controller,
			"block_owner_deletion": owner.BlockOwnerDeletion != nil && *owner.BlockOwnerDeletion,
		}
		evs = append(evs, n.buildEvidence(ObservationOwnershipReference, subject, ownerData))
	}

	// ConfigMap references
	seenCM := make(map[string]bool)
	for _, cmName := range configMapRefs {
		if cmName != "" && !seenCM[cmName] {
			seenCM[cmName] = true
			targetCM := BuildIdentity(n.clusterID, TypeConfigMap, dep.ObjectMeta.Namespace, cmName)
			refData := map[string]any{
				"reference_type": "config_map_ref",
				"target":         targetCM,
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	// Secret references (name only!)
	seenSec := make(map[string]bool)
	for _, secName := range secretRefs {
		if secName != "" && !seenSec[secName] {
			seenSec[secName] = true
			targetSec := BuildIdentity(n.clusterID, TypeSecret, dep.ObjectMeta.Namespace, secName)
			refData := map[string]any{
				"reference_type": "secret_ref",
				"target":         targetSec,
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	// ServiceAccount reference
	if sa != "" && sa != "default" {
		targetSA := BuildIdentity(n.clusterID, TypeServiceAccount, dep.ObjectMeta.Namespace, sa)
		refData := map[string]any{
			"reference_type": "service_account_ref",
			"target":         targetSA,
		}
		evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
	}

	return evs
}

// NormalizeReplicaSet produces evidence for a ReplicaSet.
func (n *Normalizer) NormalizeReplicaSet(rs *ReplicaSet) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeReplicaSet, rs.ObjectMeta.Namespace, rs.ObjectMeta.Name)

	configData := map[string]any{
		"replicas":   rs.Spec.Replicas,
		"selector":   rs.Spec.Selector.MatchLabels,
		"cluster_id": n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, configData),
	}

	// Owner references (e.g. ReplicaSet owned by Deployment)
	for _, owner := range rs.ObjectMeta.OwnerReferences {
		ownerIdentity := BuildIdentity(n.clusterID, owner.Kind, rs.ObjectMeta.Namespace, owner.Name)
		ownerData := map[string]any{
			"owner":                ownerIdentity,
			"owner_kind":           owner.Kind,
			"owner_name":           owner.Name,
			"owner_uid":            owner.UID,
			"controller":           owner.Controller != nil && *owner.Controller,
			"block_owner_deletion": owner.BlockOwnerDeletion != nil && *owner.BlockOwnerDeletion,
		}
		evs = append(evs, n.buildEvidence(ObservationOwnershipReference, subject, ownerData))
	}

	return evs
}

// NormalizeService produces evidence for a Service.
func (n *Normalizer) NormalizeService(svc *Service) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeService, svc.ObjectMeta.Namespace, svc.ObjectMeta.Name)

	ports := make([]map[string]any, 0, len(svc.Spec.Ports))
	for _, p := range svc.Spec.Ports {
		ports = append(ports, map[string]any{
			"name":        p.Name,
			"port":        p.Port,
			"target_port": p.TargetPort,
			"protocol":    p.Protocol,
			"node_port":   p.NodePort,
		})
	}

	configData := map[string]any{
		"type":        svc.Spec.Type,
		"cluster_ip":  svc.Spec.ClusterIP,
		"cluster_ips": svc.Spec.ClusterIPs,
		"ports":       ports,
		"selector":    svc.Spec.Selector,
		"cluster_id":  n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, configData),
	}

	// Crucial for Core Engine's RuntimeConnectionRule:
	// A Service with a ClusterIP provides a network endpoint that downstream
	// clients connect to. Emit RESOURCE_REFERENCE on the Service subject
	// with {"address": cluster_ip, "port": port}.
	if svc.Spec.ClusterIP != "" && svc.Spec.ClusterIP != "None" {
		for _, p := range svc.Spec.Ports {
			if p.Port > 0 {
				refData := map[string]any{
					"address":        svc.Spec.ClusterIP,
					"port":           p.Port,
					"protocol":       p.Protocol,
					"service_name":   svc.ObjectMeta.Name,
					"reference_type": "service_endpoint",
				}
				evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
			}
		}
	}

	return evs
}

// NormalizeIngress produces evidence for an Ingress.
func (n *Normalizer) NormalizeIngress(ing *Ingress) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeIngress, ing.ObjectMeta.Namespace, ing.ObjectMeta.Name)

	rules := make([]map[string]any, 0, len(ing.Spec.Rules))
	servicesReferenced := make([]string, 0)
	tlsSecretsReferenced := make([]string, 0)

	// Explicit defaultBackend reference
	if ing.Spec.DefaultBackend != nil && ing.Spec.DefaultBackend.Service != nil && ing.Spec.DefaultBackend.Service.Name != "" {
		servicesReferenced = append(servicesReferenced, ing.Spec.DefaultBackend.Service.Name)
	}

	for _, rule := range ing.Spec.Rules {
		ruleInfo := map[string]any{
			"host": rule.Host,
		}
		if rule.HTTP != nil {
			paths := make([]map[string]any, 0, len(rule.HTTP.Paths))
			for _, p := range rule.HTTP.Paths {
				pathInfo := map[string]any{
					"path":      p.Path,
					"path_type": p.PathType,
				}
				if p.Backend.Service != nil && p.Backend.Service.Name != "" {
					pathInfo["service_name"] = p.Backend.Service.Name
					pathInfo["service_port"] = p.Backend.Service.Port.Number
					servicesReferenced = append(servicesReferenced, p.Backend.Service.Name)
				}
				paths = append(paths, pathInfo)
			}
			ruleInfo["paths"] = paths
		}
		rules = append(rules, ruleInfo)
	}

	for _, tls := range ing.Spec.TLS {
		if tls.SecretName != "" {
			tlsSecretsReferenced = append(tlsSecretsReferenced, tls.SecretName)
		}
	}

	configData := map[string]any{
		"ingress_class": ing.Spec.IngressClassName,
		"rules":         rules,
		"cluster_id":    n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, configData),
	}

	// Explicit Service backend references
	seenSvc := make(map[string]bool)
	for _, svcName := range servicesReferenced {
		if svcName != "" && !seenSvc[svcName] {
			seenSvc[svcName] = true
			targetSvc := BuildIdentity(n.clusterID, TypeService, ing.ObjectMeta.Namespace, svcName)
			refData := map[string]any{
				"reference_type": "ingress_backend_ref",
				"target":         targetSvc,
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	// TLS secret references (names only!)
	seenSec := make(map[string]bool)
	for _, secName := range tlsSecretsReferenced {
		if secName != "" && !seenSec[secName] {
			seenSec[secName] = true
			targetSec := BuildIdentity(n.clusterID, TypeSecret, ing.ObjectMeta.Namespace, secName)
			refData := map[string]any{
				"reference_type": "ingress_tls_secret",
				"target":         targetSec,
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	return evs
}

// NormalizePod produces evidence for a Pod.
func (n *Normalizer) NormalizePod(pod *Pod) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypePod, pod.ObjectMeta.Namespace, pod.ObjectMeta.Name)

	containerPorts := make([]map[string]any, 0)
	configMapRefs := make([]string, 0)
	secretRefs := make([]string, 0)
	pvcRefs := make([]string, 0)

	inspectContainers := func(containers []Container) {
		for _, c := range containers {
			for _, p := range c.Ports {
				containerPorts = append(containerPorts, map[string]any{
					"container":      c.Name,
					"container_port": p.ContainerPort,
					"host_port":      p.HostPort,
					"protocol":       p.Protocol,
				})
			}
			for _, e := range c.Env {
				if e.ValueFrom != nil {
					if e.ValueFrom.ConfigMapKeyRef != nil && e.ValueFrom.ConfigMapKeyRef.Name != "" {
						configMapRefs = append(configMapRefs, e.ValueFrom.ConfigMapKeyRef.Name)
					}
					if e.ValueFrom.SecretKeyRef != nil && e.ValueFrom.SecretKeyRef.Name != "" {
						secretRefs = append(secretRefs, e.ValueFrom.SecretKeyRef.Name)
					}
				}
			}
			for _, ef := range c.EnvFrom {
				if ef.ConfigMapRef != nil && ef.ConfigMapRef.Name != "" {
					configMapRefs = append(configMapRefs, ef.ConfigMapRef.Name)
				}
				if ef.SecretRef != nil && ef.SecretRef.Name != "" {
					secretRefs = append(secretRefs, ef.SecretRef.Name)
				}
			}
		}
	}

	inspectContainers(pod.Spec.Containers)
	inspectContainers(pod.Spec.InitContainers)

	for _, v := range pod.Spec.Volumes {
		if v.ConfigMap != nil && v.ConfigMap.Name != "" {
			configMapRefs = append(configMapRefs, v.ConfigMap.Name)
		}
		if v.Secret != nil && v.Secret.SecretName != "" {
			secretRefs = append(secretRefs, v.Secret.SecretName)
		}
		if v.Projected != nil {
			for _, s := range v.Projected.Sources {
				if s.ConfigMap != nil && s.ConfigMap.Name != "" {
					configMapRefs = append(configMapRefs, s.ConfigMap.Name)
				}
				if s.Secret != nil && s.Secret.Name != "" {
					secretRefs = append(secretRefs, s.Secret.Name)
				}
			}
		}
		if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName != "" {
			pvcRefs = append(pvcRefs, v.PersistentVolumeClaim.ClaimName)
		}
	}

	sa := pod.Spec.ServiceAccountName
	if sa == "" {
		sa = pod.Spec.ServiceAccount
	}

	configData := map[string]any{
		"node_name":       pod.Spec.NodeName,
		"phase":           pod.Status.Phase,
		"pod_ip":          pod.Status.PodIP,
		"host_ip":         pod.Status.HostIP,
		"service_account": sa,
		"ports":           containerPorts,
		"cluster_id":      n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, configData),
	}

	// Owner references (e.g. Pod owned by ReplicaSet)
	for _, owner := range pod.ObjectMeta.OwnerReferences {
		ownerIdentity := BuildIdentity(n.clusterID, owner.Kind, pod.ObjectMeta.Namespace, owner.Name)
		ownerData := map[string]any{
			"owner":                ownerIdentity,
			"owner_kind":           owner.Kind,
			"owner_name":           owner.Name,
			"owner_uid":            owner.UID,
			"controller":           owner.Controller != nil && *owner.Controller,
			"block_owner_deletion": owner.BlockOwnerDeletion != nil && *owner.BlockOwnerDeletion,
		}
		evs = append(evs, n.buildEvidence(ObservationOwnershipReference, subject, ownerData))
	}

	// Pod IP Endpoint mapping for RuntimeConnectionRule
	if pod.Status.PodIP != "" {
		for _, cp := range containerPorts {
			if port, ok := cp["container_port"].(int); ok && port > 0 {
				proto, _ := cp["protocol"].(string)
				refData := map[string]any{
					"address":        pod.Status.PodIP,
					"port":           port,
					"protocol":       proto,
					"reference_type": "pod_endpoint",
				}
				evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
			}
		}
	}

	// 1. Node reference (pod_scheduled_node)
	if pod.Spec.NodeName != "" {
		targetNode := BuildIdentity(n.clusterID, TypeNode, "", pod.Spec.NodeName)
		refData := map[string]any{
			"reference_type": "pod_scheduled_node",
			"target":         targetNode,
		}
		evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
	}

	// 2. ConfigMap references (config_map_ref)
	seenCM := make(map[string]bool)
	for _, cmName := range configMapRefs {
		if cmName != "" && !seenCM[cmName] {
			seenCM[cmName] = true
			targetCM := BuildIdentity(n.clusterID, TypeConfigMap, pod.ObjectMeta.Namespace, cmName)
			refData := map[string]any{
				"reference_type": "config_map_ref",
				"target":         targetCM,
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	// 3. Secret references (secret_ref) - metadata only, ZERO SECRET CUSTODY
	seenSec := make(map[string]bool)
	for _, secName := range secretRefs {
		if secName != "" && !seenSec[secName] {
			seenSec[secName] = true
			targetSec := BuildIdentity(n.clusterID, TypeSecret, pod.ObjectMeta.Namespace, secName)
			refData := map[string]any{
				"reference_type": "secret_ref",
				"target":         targetSec,
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	// 4. PVC references (pvc_mount_ref)
	seenPVC := make(map[string]bool)
	for _, pvc := range pvcRefs {
		if pvc != "" && !seenPVC[pvc] {
			seenPVC[pvc] = true
			targetPVC := BuildIdentity(n.clusterID, TypePersistentVolumeClaim, pod.ObjectMeta.Namespace, pvc)
			refData := map[string]any{
				"reference_type": "pvc_mount_ref",
				"target":         targetPVC,
			}
			evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
		}
	}

	// 5. ServiceAccount reference (service_account_ref)
	if sa != "" {
		targetSA := BuildIdentity(n.clusterID, TypeServiceAccount, pod.ObjectMeta.Namespace, sa)
		refData := map[string]any{
			"reference_type": "service_account_ref",
			"target":         targetSA,
		}
		evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
	}

	return evs
}

// NormalizeServiceAccount produces evidence for a ServiceAccount.
func (n *Normalizer) NormalizeServiceAccount(sa *ServiceAccount) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeServiceAccount, sa.ObjectMeta.Namespace, sa.ObjectMeta.Name)
	data := map[string]any{
		"name":       sa.ObjectMeta.Name,
		"namespace":  sa.ObjectMeta.Namespace,
		"cluster_id": n.clusterID,
	}
	return []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, data),
	}
}

// NormalizeConfigMap produces evidence for a ConfigMap.
func (n *Normalizer) NormalizeConfigMap(cm *ConfigMap) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeConfigMap, cm.ObjectMeta.Namespace, cm.ObjectMeta.Name)

	keys := make([]string, 0, len(cm.Data))
	for k := range cm.Data {
		keys = append(keys, k)
	}

	data := map[string]any{
		"name":       cm.ObjectMeta.Name,
		"namespace":  cm.ObjectMeta.Namespace,
		"keys":       keys,
		"cluster_id": n.clusterID,
	}

	if fingerprints := ParseValueFingerprints(cm.ObjectMeta.Annotations, keys); len(fingerprints) > 0 {
		data["fingerprints"] = fingerprints
	}

	return []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, data),
	}
}

// NormalizeSecret produces evidence for a Secret strictly containing metadata and key names.
// HARD SECURITY BOUNDARY: No secret values or stringData ever enter evidence.
func (n *Normalizer) NormalizeSecret(sec *SecretMetadata) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypeSecret, sec.ObjectMeta.Namespace, sec.ObjectMeta.Name)

	data := map[string]any{
		"name":       sec.ObjectMeta.Name,
		"namespace":  sec.ObjectMeta.Namespace,
		"type":       sec.Type,
		"key_names":  sec.KeyNames,
		"cluster_id": n.clusterID,
	}

	if fingerprints := ParseValueFingerprints(sec.ObjectMeta.Annotations, sec.KeyNames); len(fingerprints) > 0 {
		data["fingerprints"] = fingerprints
	}

	return []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, data),
	}
}

// NormalizePVC produces evidence for a PersistentVolumeClaim.
func (n *Normalizer) NormalizePVC(pvc *PersistentVolumeClaim) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypePersistentVolumeClaim, pvc.ObjectMeta.Namespace, pvc.ObjectMeta.Name)

	data := map[string]any{
		"name":          pvc.ObjectMeta.Name,
		"namespace":     pvc.ObjectMeta.Namespace,
		"volume_name":   pvc.Spec.VolumeName,
		"storage_class": pvc.Spec.StorageClassName,
		"access_modes":  pvc.Spec.AccessModes,
		"phase":         pvc.Status.Phase,
		"cluster_id":    n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, data),
	}

	if pvc.Spec.VolumeName != "" {
		targetPV := BuildIdentity(n.clusterID, TypePersistentVolume, "", pvc.Spec.VolumeName)
		refData := map[string]any{
			"reference_type": "bound_persistent_volume",
			"target":         targetPV,
		}
		evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
	}

	return evs
}

// NormalizePV produces evidence for a PersistentVolume.
func (n *Normalizer) NormalizePV(pv *PersistentVolume) []*corev1.Evidence {
	subject := BuildIdentity(n.clusterID, TypePersistentVolume, "", pv.ObjectMeta.Name)

	data := map[string]any{
		"name":          pv.ObjectMeta.Name,
		"storage_class": pv.Spec.StorageClassName,
		"capacity":      pv.Spec.Capacity,
		"access_modes":  pv.Spec.AccessModes,
		"phase":         pv.Status.Phase,
		"cluster_id":    n.clusterID,
	}

	evs := []*corev1.Evidence{
		n.buildEvidence(ObservationConfiguration, subject, data),
	}

	if pv.Spec.ClaimRef != nil && pv.Spec.ClaimRef.Name != "" {
		targetPVC := BuildIdentity(n.clusterID, TypePersistentVolumeClaim, pv.Spec.ClaimRef.Namespace, pv.Spec.ClaimRef.Name)
		refData := map[string]any{
			"reference_type": "bound_claim",
			"target":         targetPVC,
		}
		evs = append(evs, n.buildEvidence(ObservationResourceReference, subject, refData))
	}

	return evs
}

// NormalizeEndpointSlice produces evidence observations for discovery.k8s.io/v1 EndpointSlices.
// It resolves:
//   - Owning Service via label "kubernetes.io/service-name" (with fallback to ownerReferences).
//   - Backend Pods via endpoint targetRef, requiring Kind == "Pod".
//   - Endpoint addresses, ports, address family, readiness, serving, and terminating conditions.
//
// Invariants:
//   - Emits CONFIGURATION evidence for the EndpointSlice itself.
//   - Emits RESOURCE_REFERENCE evidence ("endpoint_slice_member") on the Service subject.
//   - Preserves readiness and termination metadata rather than silently discarding non-ready endpoints.
//   - Evaluates routing policy: endpoints marked terminating or non-ready (without publishNotReadyAddresses)
//     have is_routing = false.
//   - NEVER emits CALLS relationships or evidence.
//   - Deterministic evidence IDs prevent collisions between distinct slices and endpoints.
func (n *Normalizer) NormalizeEndpointSlice(slice *EndpointSlice, svc ...*Service) []*corev1.Evidence {
	if slice == nil {
		return nil
	}

	var evs []*corev1.Evidence

	// 1. EndpointSlice configuration evidence
	sliceSubject := BuildIdentity(n.clusterID, TypeEndpointSlice, slice.ObjectMeta.Namespace, slice.ObjectMeta.Name)
	configData := map[string]any{
		"name":         slice.ObjectMeta.Name,
		"namespace":    slice.ObjectMeta.Namespace,
		"address_type": slice.AddressType,
		"labels":       slice.ObjectMeta.Labels,
		"cluster_id":   n.clusterID,
	}
	configBytes, _ := json.Marshal(configData)
	evs = append(evs, &corev1.Evidence{
		Id:              DeterministicEvidenceID("endpoint_slice_config", n.clusterID, slice.ObjectMeta.Namespace, slice.ObjectMeta.Name),
		Source:          n.source(),
		ObservedAt:      n.observedAt(),
		ObservationType: ObservationConfiguration,
		Subject:         sliceSubject,
		Data:            configBytes,
	})

	// 2. Resolve owning Service name from kubernetes.io/service-name label
	serviceName := ""
	if slice.ObjectMeta.Labels != nil {
		serviceName = slice.ObjectMeta.Labels["kubernetes.io/service-name"]
	}
	if serviceName == "" {
		for _, owner := range slice.ObjectMeta.OwnerReferences {
			if strings.EqualFold(owner.Kind, "service") && owner.Name != "" {
				serviceName = owner.Name
				break
			}
		}
	}

	if serviceName == "" {
		// Without an associated Service, cannot establish Service-to-Pod routing references
		return evs
	}

	serviceSubject := BuildIdentity(n.clusterID, TypeService, slice.ObjectMeta.Namespace, serviceName)

	// Determine publishNotReadyAddresses from the associated Service specification.
	// Invariants:
	// - Service.spec.publishNotReadyAddresses is the authoritative source of truth.
	// - Annotations must NOT infer or override the Service specification.
	// - If the associated Service is nil or not resolved, follow conservative default (false).
	publishNotReady := false
	if len(svc) > 0 && svc[0] != nil {
		if svc[0].ObjectMeta.Name == serviceName {
			publishNotReady = svc[0].Spec.PublishNotReadyAddresses
		}
	}

	// 3. Process endpoints
	for epIdx, ep := range slice.Endpoints {
		var targetPod *corev1.ResourceIdentity
		if ep.TargetRef != nil {
			podNamespace := ep.TargetRef.Namespace
			if podNamespace == "" {
				podNamespace = slice.ObjectMeta.Namespace
			}
			targetPod = BuildIdentity(n.clusterID, strings.ToLower(ep.TargetRef.Kind), podNamespace, ep.TargetRef.Name)
		}

		// Readiness, serving, terminating conditions
		isReady := ep.Conditions.Ready != nil && *ep.Conditions.Ready
		isServing := ep.Conditions.Serving != nil && *ep.Conditions.Serving
		isTerminating := ep.Conditions.Terminating != nil && *ep.Conditions.Terminating

		// Routing policy:
		// Do not claim an endpoint is receiving traffic merely because it appears in an EndpointSlice.
		// - If terminating: NOT routing (terminating pods are shutting down/draining).
		// - If publishNotReady: routing if not terminating.
		// - If ready: routing if not terminating.
		// - If ready is nil but serving is true: routing if not terminating.
		// - Otherwise (unready): NOT routing.
		isRouting := false
		if !isTerminating {
			if publishNotReady {
				isRouting = true
			} else if ep.Conditions.Ready != nil {
				isRouting = isReady
			} else if ep.Conditions.Serving != nil {
				isRouting = isServing
			}
		}

		primaryAddr := ""
		if len(ep.Addresses) > 0 {
			primaryAddr = ep.Addresses[0]
		}

		targetProviderID := ""
		if targetPod != nil {
			targetProviderID = targetPod.ProviderId
		}

		evID := DeterministicEvidenceID(
			"endpoint_slice_member",
			n.clusterID,
			slice.ObjectMeta.Namespace,
			slice.ObjectMeta.Name,
			serviceName,
			targetProviderID,
			slice.AddressType,
			primaryAddr,
			fmt.Sprintf("%d", epIdx),
		)

		portsData := make([]map[string]any, 0, len(slice.Ports))
		for _, p := range slice.Ports {
			portMap := map[string]any{}
			if p.Name != nil {
				portMap["name"] = *p.Name
			}
			if p.Port != nil {
				portMap["port"] = *p.Port
			}
			if p.Protocol != nil {
				portMap["protocol"] = *p.Protocol
			}
			if p.AppProtocol != nil {
				portMap["app_protocol"] = *p.AppProtocol
			}
			portsData = append(portsData, portMap)
		}

		refData := map[string]any{
			"reference_type":              "endpoint_slice_member",
			"service_name":                serviceName,
			"endpoint_slice_name":         slice.ObjectMeta.Name,
			"namespace":                   slice.ObjectMeta.Namespace,
			"address_type":                slice.AddressType,
			"addresses":                   ep.Addresses,
			"ports":                       portsData,
			"ready":                       isReady,
			"serving":                     isServing,
			"terminating":                 isTerminating,
			"publish_not_ready_addresses": publishNotReady,
			"is_routing":                  isRouting,
		}

		if targetPod != nil {
			refData["target"] = targetPod
		} else {
			refData["target"] = nil
		}

		dataBytes, _ := json.Marshal(refData)
		evs = append(evs, &corev1.Evidence{
			Id:              evID,
			Source:          n.source(),
			ObservedAt:      n.observedAt(),
			ObservationType: ObservationResourceReference,
			Subject:         serviceSubject,
			Data:            dataBytes,
		})
	}

	return evs
}
