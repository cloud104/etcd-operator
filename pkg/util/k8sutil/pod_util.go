// Copyright 2016 The etcd-operator Authors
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
	"fmt"
	"github.com/cloud104/etcd-operator/pkg/util/etcdutil"
	"k8s.io/apimachinery/pkg/util/intstr"

	api "github.com/cloud104/etcd-operator/pkg/apis/etcd/v1beta2"
	"k8s.io/api/core/v1"
)

const (
	etcdVolumeName = "etcd-data"
)

func etcdVolumeMounts() []v1.VolumeMount {
	return []v1.VolumeMount{
		{Name: etcdVolumeName, MountPath: etcdVolumeMountDir},
	}
}

func etcdContainer(cmd []string, repo, version string) v1.Container {
	c := v1.Container{
		Command: cmd,
		Name:    "etcd",
		Image:   ImageName(repo, version),
		Ports: []v1.ContainerPort{
			{
				Name:          "server",
				ContainerPort: int32(2380),
				Protocol:      v1.ProtocolTCP,
			},
			{
				Name:          "client",
				ContainerPort: int32(EtcdClientPort),
				Protocol:      v1.ProtocolTCP,
			},

			{
				Name:          "metrics",
				ContainerPort: int32(2381),
				Protocol:      v1.ProtocolTCP,
			},
		},
		VolumeMounts: etcdVolumeMounts(),
	}

	return c
}

func containerWithProbes(c v1.Container, lp *v1.Probe, rp *v1.Probe, st *v1.Probe) v1.Container {
	c.LivenessProbe = lp
	if rp != nil {
		c.ReadinessProbe = rp
	}
	if st != nil {
		c.StartupProbe = st
	}
	return c
}

func containerWithRequirements(c v1.Container, r v1.ResourceRequirements) v1.Container {
	c.Resources = r
	return c
}

// NewEtcdLivessProbe checks if the local etcd process is alive.
// Uses a long period (60s) because a failure kills the container (restartPolicy: Never).
func NewEtcdLivessProbe(path string, isSecure bool) *v1.Probe {
	return &v1.Probe{
		ProbeHandler: v1.ProbeHandler{
			HTTPGet: &v1.HTTPGetAction{
				Path: path,
				Port: intstr.IntOrString{
					Type:   intstr.Int,
					IntVal: 2381,
				},
				Scheme:      "HTTP",
				HTTPHeaders: nil,
			},
		},
		InitialDelaySeconds: 10,
		TimeoutSeconds:      10,
		PeriodSeconds:       60,
		FailureThreshold:    3,
	}
}

// NewEtcdReadynessProbe checks if the member has Raft quorum and is ready to serve client traffic.
// Failures only remove the pod from Service endpoints without killing the container.
func NewEtcdReadynessProbe(path string, isSecure bool) *v1.Probe {
	return &v1.Probe{
		ProbeHandler: v1.ProbeHandler{
			HTTPGet: &v1.HTTPGetAction{
				Path: path,
				Port: intstr.IntOrString{
					Type:   intstr.Int,
					IntVal: 2381,
				},
				Scheme:      "HTTP",
				HTTPHeaders: nil,
			},
		},
		InitialDelaySeconds: 1,
		TimeoutSeconds:      5,
		PeriodSeconds:       5,
		FailureThreshold:    3,
	}
}

// NewEtcdStartupProbe gives etcd up to 240s (24 * 10s) to finish initial DB load,
// snapshot restore, and corruption checks before liveness probes take over.
func NewEtcdStartupProbe(path string, isSecure bool) *v1.Probe {
	return &v1.Probe{
		ProbeHandler: v1.ProbeHandler{
			HTTPGet: &v1.HTTPGetAction{
				Path: path,
				Port: intstr.IntOrString{
					Type:   intstr.Int,
					IntVal: 2381,
				},
				Scheme:      "HTTP",
				HTTPHeaders: nil,
			},
		},
		InitialDelaySeconds: 10,
		TimeoutSeconds:      10,
		PeriodSeconds:       10,
		FailureThreshold:    24,
	}
}

func NewEtcdProbe(isSecure bool) *v1.Probe {
	// etcd pod is healthy only if it can participate in consensus
	cmd := "ETCDCTL_API=3 etcdctl endpoint status"
	if isSecure {
		tlsFlags := fmt.Sprintf("--cert=%[1]s/%[2]s --key=%[1]s/%[3]s --cacert=%[1]s/%[4]s", operatorEtcdTLSDir, etcdutil.CliCertFile, etcdutil.CliKeyFile, etcdutil.CliCAFile)
		cmd = fmt.Sprintf("ETCDCTL_API=3 etcdctl --endpoints=https://localhost:%d %s endpoint status", EtcdClientPort, tlsFlags)
	}
	return &v1.Probe{
		ProbeHandler: v1.ProbeHandler{
			Exec: &v1.ExecAction{Command: []string{"/bin/sh", "-ec", cmd}},
		},
		InitialDelaySeconds: 10,
		TimeoutSeconds:      10,
		PeriodSeconds:       60,
		FailureThreshold:    3,
	}
}

func mergeProbe(base *v1.Probe, override *api.Probe) *v1.Probe {
	if override == nil {
		return base
	}

	var res *v1.Probe
	if base == nil {
		res = &v1.Probe{}
	} else {
		res = base.DeepCopy()
	}

	switch {
	case override.Exec != nil || override.TCPSocket != nil || override.GRPC != nil:
		res.ProbeHandler = *override.ProbeHandler.DeepCopy()
	case override.HTTPGet != nil:
		if res.HTTPGet == nil {
			res.ProbeHandler = *override.ProbeHandler.DeepCopy()
		} else {
			if override.HTTPGet.Path != "" {
				res.HTTPGet.Path = override.HTTPGet.Path
			}
			if override.HTTPGet.Port.IntVal != 0 || override.HTTPGet.Port.StrVal != "" {
				res.HTTPGet.Port = override.HTTPGet.Port
			}
			if override.HTTPGet.Host != "" {
				res.HTTPGet.Host = override.HTTPGet.Host
			}
			if override.HTTPGet.Scheme != "" {
				res.HTTPGet.Scheme = override.HTTPGet.Scheme
			}
			if len(override.HTTPGet.HTTPHeaders) > 0 {
				res.HTTPGet.HTTPHeaders = make([]v1.HTTPHeader, len(override.HTTPGet.HTTPHeaders))
				copy(res.HTTPGet.HTTPHeaders, override.HTTPGet.HTTPHeaders)
			}
		}
	}

	if override.InitialDelaySeconds != nil {
		res.InitialDelaySeconds = *override.InitialDelaySeconds
	}
	if override.TimeoutSeconds != nil {
		res.TimeoutSeconds = *override.TimeoutSeconds
	}
	if override.PeriodSeconds != nil {
		res.PeriodSeconds = *override.PeriodSeconds
	}
	if override.SuccessThreshold != nil {
		res.SuccessThreshold = *override.SuccessThreshold
	}
	if override.FailureThreshold != nil {
		res.FailureThreshold = *override.FailureThreshold
	}
	if override.TerminationGracePeriodSeconds != nil {
		grace := *override.TerminationGracePeriodSeconds
		res.TerminationGracePeriodSeconds = &grace
	}

	return res
}

func applyPodPolicy(clusterName string, pod *v1.Pod, policy *api.PodPolicy) {
	if policy == nil {
		return
	}

	if policy.Affinity != nil {
		pod.Spec.Affinity = policy.Affinity
	}

	if len(policy.NodeSelector) != 0 {
		pod = PodWithNodeSelector(pod, policy.NodeSelector)
	}
	if len(policy.Tolerations) != 0 {
		pod.Spec.Tolerations = policy.Tolerations
	}

	mergeLabels(pod.Labels, policy.Labels)

	for i := range pod.Spec.Containers {
		pod.Spec.Containers[i] = containerWithRequirements(pod.Spec.Containers[i], policy.Resources)
		if pod.Spec.Containers[i].Name == "etcd" {
			pod.Spec.Containers[i].Env = append(pod.Spec.Containers[i].Env, policy.EtcdEnv...)
			pod.Spec.Containers[i].LivenessProbe = mergeProbe(pod.Spec.Containers[i].LivenessProbe, policy.LivenessProbe)
			pod.Spec.Containers[i].ReadinessProbe = mergeProbe(pod.Spec.Containers[i].ReadinessProbe, policy.ReadinessProbe)
			pod.Spec.Containers[i].StartupProbe = mergeProbe(pod.Spec.Containers[i].StartupProbe, policy.StartupProbe)
		}
	}

	for i := range pod.Spec.InitContainers {
		pod.Spec.InitContainers[i] = containerWithRequirements(pod.Spec.InitContainers[i], policy.Resources)
	}

	for key, value := range policy.Annotations {
		pod.ObjectMeta.Annotations[key] = value
	}
}

// IsPodReady returns false if the Pod Status is nil
func IsPodReady(pod *v1.Pod) bool {
	condition := getPodReadyCondition(&pod.Status)
	return condition != nil && condition.Status == v1.ConditionTrue
}

func getPodReadyCondition(status *v1.PodStatus) *v1.PodCondition {
	for i := range status.Conditions {
		if status.Conditions[i].Type == v1.PodReady {
			return &status.Conditions[i]
		}
	}
	return nil
}

func PodSpecToPrettyJSON(pod *v1.Pod) (string, error) {
	bytes, err := json.MarshalIndent(pod.Spec, "", "    ")
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}
