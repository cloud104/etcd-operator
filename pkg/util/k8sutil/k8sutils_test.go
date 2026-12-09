// Copyright 2017 The etcd-operator Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package k8sutil

import (
	"encoding/json"
	"testing"

	api "github.com/cloud104/etcd-operator/pkg/apis/etcd/v1beta2"
	"github.com/cloud104/etcd-operator/pkg/util/etcdutil"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestDefaultBusyboxImageName(t *testing.T) {
	policy := &api.PodPolicy{}
	image := imageNameBusybox(policy)
	expected := defaultBusyboxImage
	if image != expected {
		t.Errorf("expect image=%s, get=%s", expected, image)
	}
}

func TestDefaultNilBusyboxImageName(t *testing.T) {
	image := imageNameBusybox(nil)
	expected := defaultBusyboxImage
	if image != expected {
		t.Errorf("expect image=%s, get=%s", expected, image)
	}
}

func TestSetBusyboxImageName(t *testing.T) {
	policy := &api.PodPolicy{
		BusyboxImage: "myRepo/busybox:1.3.2",
	}
	image := imageNameBusybox(policy)
	expected := "myRepo/busybox:1.3.2"
	if image != expected {
		t.Errorf("expect image=%s, get=%s", expected, image)
	}
}

func TestNewEtcdPodProbes(t *testing.T) {
	m := &etcdutil.Member{
		Name:      "k8s-test",
		Namespace: "tstetcd03",
	}
	initialCluster := []string{"k8s-test=http://k8s-test.k8s.tstetcd03.svc:2380"}

	tests := []struct {
		name              string
		version           string
		expectExecProbes  bool
		expectLivePath    string
		expectReadyPath   string
		expectStartupPath string
	}{
		{
			name:             "etcd < 3.5.7 uses exec probes without startupProbe",
			version:          "3.5.6",
			expectExecProbes: true,
		},
		{
			name:              "etcd 3.5.7..3.5.11 uses /health HTTP probes",
			version:           "3.5.9",
			expectLivePath:    "/health?exclude=NOSPACE&serializable=true",
			expectReadyPath:   "/health?serializable=false",
			expectStartupPath: "/health?exclude=NOSPACE&serializable=true",
		},
		{
			name:              "etcd >= 3.5.12 uses /livez and /readyz HTTP probes",
			version:           "3.5.16",
			expectLivePath:    "/livez",
			expectReadyPath:   "/readyz",
			expectStartupPath: "/livez",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cs := api.ClusterSpec{
				Version:    tc.version,
				Repository: "quay.io/coreos/etcd",
			}
			pod := newEtcdPod(m, initialCluster, "k8s", "new", "token", cs)
			c := pod.Spec.Containers[0]

			if tc.expectExecProbes {
				if c.LivenessProbe == nil || c.LivenessProbe.Exec == nil {
					t.Fatalf("expected exec livenessProbe for version %s", tc.version)
				}
				if c.ReadinessProbe == nil || c.ReadinessProbe.Exec == nil {
					t.Fatalf("expected exec readinessProbe for version %s", tc.version)
				}
				if c.StartupProbe != nil {
					t.Fatalf("expected nil startupProbe for version %s", tc.version)
				}
				return
			}

			if c.LivenessProbe == nil || c.LivenessProbe.HTTPGet == nil || c.LivenessProbe.HTTPGet.Path != tc.expectLivePath {
				t.Errorf("expected livenessProbe path=%s, got %+v", tc.expectLivePath, c.LivenessProbe)
			}
			if c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil || c.ReadinessProbe.HTTPGet.Path != tc.expectReadyPath {
				t.Errorf("expected readinessProbe path=%s, got %+v", tc.expectReadyPath, c.ReadinessProbe)
			}
			if c.StartupProbe == nil || c.StartupProbe.HTTPGet == nil || c.StartupProbe.HTTPGet.Path != tc.expectStartupPath {
				t.Fatalf("expected startupProbe path=%s, got %+v", tc.expectStartupPath, c.StartupProbe)
			}
			if c.StartupProbe.FailureThreshold != 24 || c.StartupProbe.PeriodSeconds != 10 {
				t.Errorf("expected startupProbe failureThreshold=24 and periodSeconds=10, got %d and %d",
					c.StartupProbe.FailureThreshold, c.StartupProbe.PeriodSeconds)
			}
		})
	}
}

func int32Ptr(v int32) *int32 {
	return &v
}

func TestCustomPodPolicyProbes(t *testing.T) {
	m := &etcdutil.Member{
		Name:      "k8s-test",
		Namespace: "tstetcd03",
	}
	initialCluster := []string{"k8s-test=http://k8s-test.k8s.tstetcd03.svc:2380"}

	t.Run("partial probe override keeps default handler and unset fields", func(t *testing.T) {
		cs := api.ClusterSpec{
			Version:    "3.5.16",
			Repository: "quay.io/coreos/etcd",
			Pod: &api.PodPolicy{
				StartupProbe: &api.Probe{
					TimeoutSeconds:   int32Ptr(20),
					FailureThreshold: int32Ptr(36),
				},
				ReadinessProbe: &api.Probe{
					TimeoutSeconds: int32Ptr(12),
				},
				LivenessProbe: &api.Probe{
					PeriodSeconds: int32Ptr(90),
				},
			},
		}

		pod := NewEtcdPod(m, initialCluster, "k8s", "new", "token", cs, metav1.OwnerReference{})
		c := pod.Spec.Containers[0]

		if c.StartupProbe.HTTPGet == nil || c.StartupProbe.HTTPGet.Path != "/livez" || c.StartupProbe.HTTPGet.Port.IntVal != 2381 {
			t.Fatalf("expected startupProbe to keep default /livez:2381 handler, got %+v", c.StartupProbe.HTTPGet)
		}
		if c.StartupProbe.InitialDelaySeconds != 10 || c.StartupProbe.TimeoutSeconds != 20 || c.StartupProbe.FailureThreshold != 36 || c.StartupProbe.PeriodSeconds != 10 {
			t.Errorf("unexpected startupProbe timers: %+v", c.StartupProbe)
		}

		if c.ReadinessProbe.HTTPGet == nil || c.ReadinessProbe.HTTPGet.Path != "/readyz" {
			t.Fatalf("expected readinessProbe to keep default /readyz handler, got %+v", c.ReadinessProbe.HTTPGet)
		}
		if c.ReadinessProbe.InitialDelaySeconds != 1 || c.ReadinessProbe.TimeoutSeconds != 12 || c.ReadinessProbe.PeriodSeconds != 5 {
			t.Errorf("unexpected readinessProbe timers: %+v", c.ReadinessProbe)
		}

		if c.LivenessProbe.HTTPGet == nil || c.LivenessProbe.HTTPGet.Path != "/livez" {
			t.Fatalf("expected livenessProbe to keep default /livez handler, got %+v", c.LivenessProbe.HTTPGet)
		}
		if c.LivenessProbe.InitialDelaySeconds != 10 || c.LivenessProbe.PeriodSeconds != 90 || c.LivenessProbe.TimeoutSeconds != 10 {
			t.Errorf("unexpected livenessProbe timers: %+v", c.LivenessProbe)
		}
	})

	t.Run("explicit initialDelaySeconds=0 overrides default via JSON unmarshal", func(t *testing.T) {
		rawPolicy := `{
			"startupProbe": {"initialDelaySeconds": 0},
			"readinessProbe": {"initialDelaySeconds": 0},
			"livenessProbe": {"timeoutSeconds": 15}
		}`
		var policy api.PodPolicy
		if err := json.Unmarshal([]byte(rawPolicy), &policy); err != nil {
			t.Fatalf("failed to unmarshal pod policy: %v", err)
		}

		cs := api.ClusterSpec{
			Version:    "3.5.16",
			Repository: "quay.io/coreos/etcd",
			Pod:        &policy,
		}

		pod := NewEtcdPod(m, initialCluster, "k8s", "new", "token", cs, metav1.OwnerReference{})
		c := pod.Spec.Containers[0]

		if c.StartupProbe.InitialDelaySeconds != 0 || c.StartupProbe.PeriodSeconds != 10 || c.StartupProbe.FailureThreshold != 24 {
			t.Errorf("expected startupProbe initialDelaySeconds=0 with default timers, got %+v", c.StartupProbe)
		}
		if c.ReadinessProbe.InitialDelaySeconds != 0 || c.ReadinessProbe.PeriodSeconds != 5 || c.ReadinessProbe.TimeoutSeconds != 5 {
			t.Errorf("expected readinessProbe initialDelaySeconds=0 with default timers, got %+v", c.ReadinessProbe)
		}
		// livenessProbe omitted initialDelaySeconds, so it must preserve the default (10s)
		if c.LivenessProbe.InitialDelaySeconds != 10 || c.LivenessProbe.TimeoutSeconds != 15 {
			t.Errorf("expected livenessProbe initialDelaySeconds=10 (default) and timeoutSeconds=15, got %+v", c.LivenessProbe)
		}
	})

	t.Run("full probe override replaces handler and timers", func(t *testing.T) {
		cs := api.ClusterSpec{
			Version:    "3.5.16",
			Repository: "quay.io/coreos/etcd",
			Pod: &api.PodPolicy{
				StartupProbe: &api.Probe{
					ProbeHandler: v1.ProbeHandler{
						HTTPGet: &v1.HTTPGetAction{
							Path:   "/health",
							Port:   intstr.FromInt(2381),
							Scheme: v1.URISchemeHTTP,
						},
					},
					InitialDelaySeconds: int32Ptr(5),
					TimeoutSeconds:      int32Ptr(15),
					PeriodSeconds:       int32Ptr(15),
					FailureThreshold:    int32Ptr(20),
				},
			},
		}

		pod := NewEtcdPod(m, initialCluster, "k8s", "new", "token", cs, metav1.OwnerReference{})
		c := pod.Spec.Containers[0]

		if c.StartupProbe.HTTPGet == nil || c.StartupProbe.HTTPGet.Path != "/health" {
			t.Fatalf("expected custom startupProbe path=/health, got %+v", c.StartupProbe.HTTPGet)
		}
		if c.StartupProbe.InitialDelaySeconds != 5 || c.StartupProbe.TimeoutSeconds != 15 || c.StartupProbe.PeriodSeconds != 15 || c.StartupProbe.FailureThreshold != 20 {
			t.Errorf("unexpected custom startupProbe timers: %+v", c.StartupProbe)
		}
	})
}
