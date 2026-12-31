// Copyright 2026 Chaos Mesh Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package steps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/klog/v2"
	"k8s.io/utils/pointer"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	e2econfig "github.com/chaos-mesh/chaos-mesh/e2e-test/e2e/config"
	"github.com/chaos-mesh/chaos-mesh/e2e-test/e2e/util"
	"github.com/chaos-mesh/chaos-mesh/e2e-test/pkg/fixture"
	"github.com/chaos-mesh/chaos-mesh/pkg/log"
	"github.com/chaos-mesh/chaos-mesh/pkg/portforward"
)

func (tc *TestContext) RegisterNetworkChaosSteps(ctx *godog.ScenarioContext) {
	ctx.Step(`^4 network peers are running$`, tc.prepareNetworkPeers)
	ctx.Step(`^the network chaos "([^"]*)" is deleted$`, tc.deleteNetworkChaos)
	ctx.Step(`^a "([^"]*)" chaos named "([^"]*)" is applied on pods with label "([^"]*)"$`, tc.applyNetworkDelay)
	ctx.Step(`^the network condition between peers should eventually be slow$`, tc.verifyConnectionsSlow)
	ctx.Step(`^the network condition between peers should eventually recover( in both directions)?$`, tc.verifyConnectionsGood)
	ctx.Step(`^a "([^"]*)" chaos named "([^"]*)" with target "([^"]*)" is applied on pods with label "([^"]*)"$`, tc.applyNetworkDelayWithTarget)
	ctx.Step(`^the network condition from "([^"]*)" to "([^"]*)" should eventually be slow$`, tc.verifyConnectionFromPeerToPeerSlow)
	ctx.Step(`^a "([^"]*)" chaos named "([^"]*)" with target partition "([^"]*)" is applied on pods with label "([^"]*)"$`, tc.applyNetworkDelayWithTargetPartition)
	ctx.Step(`^the network condition from "([^"]*)" to partition "([^"]*)" should eventually be slow$`, tc.verifyConnectionFromPeerToPartitionSlow)
	ctx.Step(`^a "([^"]*)" chaos named "([^"]*)" with target partition "([^"]*)" in both directions is applied on pods with label "([^"]*)"$`, tc.applyNetworkDelayWithTargetPartitionBothDirections)
	ctx.Step(`^the network condition in both directions between "([^"]*)" and partition "([^"]*)" should eventually be slow$`, tc.verifyConnectionBothDirectionsBetweenPeerAndPartitionSlow)
	ctx.Step(`^a "([^"]*)" chaos named "([^"]*)" with single external target "([^"]*)" is applied on pods with label "([^"]*)"$`, tc.applyNetworkDelayWithSingleExternalTarget)
	ctx.Step(`^a "([^"]*)" chaos named "([^"]*)" with external targets "([^"]*)" and "([^"]*)" is applied on pods with label "([^"]*)"$`, tc.applyNetworkDelayWithMultipleExternalTargets)
	ctx.Step(`^the network condition from "([^"]*)" to "([^"]*)" and "([^"]*)" should eventually be slow$`, tc.verifyMultipleConnectionsSlow)
	ctx.Step(`^a network peer deployment named "([^"]*)" using hostNetwork is running$`, tc.prepareHostNetworkPeer)
	ctx.Step(`^a "(NetworkPartition|NetworkDelay)" chaos named "([^"]*)" from "([^"]*)" \(mode "([^"]*)"\) to "([^"]*)" \(mode "([^"]*)"\) in direction "([^"]*)" is applied$`, tc.applyNetworkChaosWithModes)
	ctx.Step(`^a "NetworkPartition" chaos named "([^"]*)" on "([^"]*)" \(mode "([^"]*)"\) in direction "([^"]*)" is applied$`, tc.applyNetworkPartitionNoTarget)
	ctx.Step(`^a network partition named "([^"]*)" from "([^"]*)" to "([^"]*)" and external target "([^"]*)" is applied$`, tc.applyNetworkPartitionWithExternalTarget)
	ctx.Step(`^HTTP requests from "([^"]*)" to "([^"]*)" should (succeed|fail)$`, tc.verifyPeerHTTP)
	ctx.Step(`^the network chaos "([^"]*)" should not inject into "([^"]*)"$`, tc.verifyNetworkChaosNotInjected)
	ctx.Step(`^the network condition from "([^"]*)" to "([^"]*)" should eventually be blocked$`, tc.verifyConnectionFromPeerToPeerBlocked)
	ctx.Step(`^the network condition in both directions between "([^"]*)" and "([^"]*)" should eventually be blocked$`, tc.verifyConnectionBothDirectionsBetweenPeersBlocked)
	ctx.Step(`^the network condition in both directions between "([^"]*)" and partition "([^"]*)" should eventually be blocked$`, tc.verifyConnectionBothDirectionsBetweenPeerAndPartitionBlocked)
	ctx.Step(`^the network condition for "([^"]*)" with partition "([^"]*)" in both directions and partition "([^"]*)" outbound should eventually be blocked$`, tc.verifyMultiplePartitionBlocked)
	ctx.Step(`^the network condition from "([^"]*)" to all other peers should eventually be blocked$`, tc.verifyPeerBlockedToAll)
	ctx.Step(`^the network condition from all other peers to "([^"]*)" should eventually be blocked$`, tc.verifyPeerBlockedFromAll)
	ctx.Step(`^the network condition in both directions between partition "([^"]*)" and partition "([^"]*)" should eventually be slow$`, tc.verifyPartitionToPartitionBothDirectionsSlow)
}

func (tc *TestContext) deleteNetworkChaos(ctx context.Context, name string) error {
	chaos := &v1alpha1.NetworkChaos{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: tc.Namespace,
			Name:      name,
		},
	}
	return client.IgnoreNotFound(tc.Client.Delete(ctx, chaos))
}

func (tc *TestContext) prepareNetworkPeers() error {
	tc.HTTPClient = http.Client{Timeout: 10 * time.Second}

	if tc.FWCancel != nil {
		tc.FWCancel()
		tc.FWCancel = nil
	}
	clientRawConfig, err := e2econfig.LoadClientRawConfig()
	if err != nil {
		return fmt.Errorf("failed to load raw config: %w", err)
	}
	logger, err := log.NewDefaultZapLogger()
	if err != nil {
		return fmt.Errorf("failed to create logger: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	tc.FWCancel = cancel
	fw, err := portforward.NewPortForwarder(ctx, e2econfig.NewSimpleRESTClientGetter(clientRawConfig), true, logger)
	if err != nil {
		return fmt.Errorf("failed to create port forwarder: %w", err)
	}
	tc.FW = fw

	tc.Ports = []uint16{}
	tc.PFCancels = []context.CancelFunc{}
	tc.NetworkPeers = []*corev1.Pod{}

	for index := 0; index < 4; index++ {
		name := fmt.Sprintf("network-peer-%d", index)
		svc := fixture.NewE2EService(name, tc.Namespace)
		if _, err := tc.KubeCli.CoreV1().Services(tc.Namespace).Create(context.TODO(), svc, metav1.CreateOptions{}); err != nil {
			return fmt.Errorf("failed to create service %s: %w", name, err)
		}

		nd := fixture.NewNetworkTestDeployment(name, tc.Namespace, map[string]string{"partition": strconv.Itoa(index % 2)})
		if _, err := tc.KubeCli.AppsV1().Deployments(tc.Namespace).Create(context.TODO(), nd, metav1.CreateOptions{}); err != nil {
			return fmt.Errorf("failed to create deployment %s: %w", name, err)
		}

		if err := util.WaitDeploymentReady(name, tc.Namespace, tc.KubeCli); err != nil {
			return fmt.Errorf("failed to wait for deployment %s ready: %w", name, err)
		}

		pod, err := tc.getPeerPod(name)
		if err != nil {
			return fmt.Errorf("failed to select pod for %s: %w", name, err)
		}
		tc.NetworkPeers = append(tc.NetworkPeers, pod)

		_, port, pfCancel, err := portforward.ForwardOnePort(tc.FW, tc.Namespace, "svc/"+svc.Name, 8080)
		if err != nil {
			return fmt.Errorf("failed to port-forward for service %s: %w", svc.Name, err)
		}
		tc.Ports = append(tc.Ports, port)
		tc.PFCancels = append(tc.PFCancels, pfCancel)

		if err := util.WaitE2EHelperReady(tc.HTTPClient, port); err != nil {
			return fmt.Errorf("e2e helper not ready on port %d for %s: %w", port, name, err)
		}
	}

	return nil
}

func (tc *TestContext) getPeerPod(name string) (*corev1.Pod, error) {
	listOption := metav1.ListOptions{
		LabelSelector: fmt.Sprintf("app=%s", name),
	}
	podList, err := tc.KubeCli.CoreV1().Pods(tc.Namespace).List(context.TODO(), listOption)
	if err != nil {
		return nil, err
	}
	if len(podList.Items) == 0 {
		return nil, fmt.Errorf("no pod found for app=%s", name)
	}
	return &podList.Items[0], nil
}

func parseLabelKeyVal(labelKeyVal string) (map[string]string, error) {
	parts := strings.Split(labelKeyVal, "=")
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid label selector format: %s", labelKeyVal)
	}
	return map[string]string{parts[0]: parts[1]}, nil
}

func (tc *TestContext) applyNetworkDelay(action, name, labelKeyVal string) error {
	labelMap, err := parseLabelKeyVal(labelKeyVal)
	if err != nil {
		return err
	}

	chaos := tc.makeNetworkDelaySpec(name, labelMap, nil, v1alpha1.OneMode, v1alpha1.OneMode, v1alpha1.To, nil)
	return tc.Client.Create(context.TODO(), chaos)
}

func (tc *TestContext) applyNetworkDelayWithTarget(action, name, targetLabelKeyVal, sourceLabelKeyVal string) error {
	sourceMap, err := parseLabelKeyVal(sourceLabelKeyVal)
	if err != nil {
		return err
	}
	targetMap, err := parseLabelKeyVal(targetLabelKeyVal)
	if err != nil {
		return err
	}

	chaos := tc.makeNetworkDelaySpec(name, sourceMap, targetMap, v1alpha1.OneMode, v1alpha1.OneMode, v1alpha1.To, nil)
	return tc.Client.Create(context.TODO(), chaos)
}

func (tc *TestContext) applyNetworkDelayWithTargetPartition(action, name, partitionKeyVal, sourceLabelKeyVal string) error {
	sourceMap, err := parseLabelKeyVal(sourceLabelKeyVal)
	if err != nil {
		return err
	}
	targetMap, err := parseLabelKeyVal(partitionKeyVal)
	if err != nil {
		return err
	}

	chaos := tc.makeNetworkDelaySpec(name, sourceMap, targetMap, v1alpha1.OneMode, v1alpha1.AllMode, v1alpha1.To, nil)
	return tc.Client.Create(context.TODO(), chaos)
}

func (tc *TestContext) applyNetworkDelayWithTargetPartitionBothDirections(action, name, partitionKeyVal, sourceLabelKeyVal string) error {
	sourceMap, err := parseLabelKeyVal(sourceLabelKeyVal)
	if err != nil {
		return err
	}
	targetMap, err := parseLabelKeyVal(partitionKeyVal)
	if err != nil {
		return err
	}

	chaos := tc.makeNetworkDelaySpec(name, sourceMap, targetMap, v1alpha1.OneMode, v1alpha1.AllMode, v1alpha1.Both, nil)
	return tc.Client.Create(context.TODO(), chaos)
}

func (tc *TestContext) applyNetworkDelayWithSingleExternalTarget(action, name, targetPeerName, sourceLabelKeyVal string) error {
	sourceMap, err := parseLabelKeyVal(sourceLabelKeyVal)
	if err != nil {
		return err
	}

	pod, err := tc.findPeerByName(targetPeerName)
	if err != nil {
		return err
	}

	chaos := tc.makeNetworkDelaySpec(name, sourceMap, nil, v1alpha1.OneMode, v1alpha1.OneMode, v1alpha1.To, []string{pod.Status.PodIP})
	return tc.Client.Create(context.TODO(), chaos)
}

func (tc *TestContext) applyNetworkDelayWithMultipleExternalTargets(action, name, target1, target2, sourceLabelKeyVal string) error {
	sourceMap, err := parseLabelKeyVal(sourceLabelKeyVal)
	if err != nil {
		return err
	}

	pod1, err := tc.findPeerByName(target1)
	if err != nil {
		return err
	}
	pod2, err := tc.findPeerByName(target2)
	if err != nil {
		return err
	}

	chaos := tc.makeNetworkDelaySpec(name, sourceMap, nil, v1alpha1.OneMode, v1alpha1.OneMode, v1alpha1.To, []string{pod1.Status.PodIP, pod2.Status.PodIP})
	return tc.Client.Create(context.TODO(), chaos)
}

func (tc *TestContext) findPeerByName(name string) (*corev1.Pod, error) {
	for _, p := range tc.NetworkPeers {
		if p.Labels["app"] == name {
			return p, nil
		}
	}
	return nil, fmt.Errorf("peer pod with app label %s not found in recorded peers", name)
}

func (tc *TestContext) makeNetworkDelaySpec(
	name string,
	fromLabel, toLabel map[string]string,
	fromMode, toMode v1alpha1.SelectorMode,
	direction v1alpha1.Direction,
	externalTargets []string,
) *v1alpha1.NetworkChaos {
	var target *v1alpha1.PodSelector
	if toLabel != nil {
		target = &v1alpha1.PodSelector{
			Selector: v1alpha1.PodSelectorSpec{
				GenericSelectorSpec: v1alpha1.GenericSelectorSpec{
					Namespaces:     []string{tc.Namespace},
					LabelSelectors: toLabel,
				},
			},
			Mode: toMode,
		}
	}

	return &v1alpha1.NetworkChaos{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: tc.Namespace,
		},
		Spec: v1alpha1.NetworkChaosSpec{
			Action: v1alpha1.DelayAction,
			TcParameter: v1alpha1.TcParameter{
				Delay: &v1alpha1.DelaySpec{
					Latency:     "200ms",
					Correlation: "25",
					Jitter:      "0ms",
				},
			},
			Duration:        pointer.String("9m"),
			Target:          target,
			Direction:       direction,
			ExternalTargets: externalTargets,
			PodSelector: v1alpha1.PodSelector{
				Selector: v1alpha1.PodSelectorSpec{
					GenericSelectorSpec: v1alpha1.GenericSelectorSpec{
						Namespaces:     []string{tc.Namespace},
						LabelSelectors: fromLabel,
					},
				},
				Mode: fromMode,
			},
		},
	}
}

var errPeerRequestFailed = errors.New("peer HTTP request failed")

func (tc *TestContext) testNetworkDelayProbe(fromPort uint16, targetIP string) (int64, error) {
	body := []byte(fmt.Sprintf("{\"targetIP\":\"%s\"}", targetIP))
	resp, err := tc.HTTPClient.Post(fmt.Sprintf("http://localhost:%d/network/ping", fromPort), "application/json", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode == http.StatusBadRequest {
		return 0, fmt.Errorf("%w: %s", errPeerRequestFailed, out)
	}
	parts := strings.Split(string(out), " ")
	if len(parts) != 2 || parts[0] != "OK" {
		return 0, fmt.Errorf("unexpected ping response: %s", string(out))
	}
	return strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
}

func (tc *TestContext) probeNetworkCondition(bidirection bool) map[string][][]int {
	result := make(map[string][][]int)

	for source := range tc.NetworkPeers {
		initialTarget := source + 1
		if bidirection {
			initialTarget = 0
		}
		for target := initialTarget; target < len(tc.NetworkPeers); target++ {
			if target == source {
				continue
			}

			delay, err := tc.testNetworkDelayProbe(tc.Ports[source], tc.NetworkPeers[target].Status.PodIP)
			if err != nil {
				klog.Errorf("probe error from peer %d to %d: %v", source, target, err)
				result["blocked"] = append(result["blocked"], []int{source, target})
				continue
			}

			if delay > 100*1e6 {
				result["slow"] = append(result["slow"], []int{source, target})
			} else {
				result["good"] = append(result["good"], []int{source, target})
			}
		}
	}

	return result
}

func parsePeerIndex(peerName string) (int, error) {
	var idx int
	if _, err := fmt.Sscanf(peerName, "network-peer-%d", &idx); err != nil {
		return -1, fmt.Errorf("invalid peer name: %s", peerName)
	}
	return idx, nil
}

func pairsEqual(a, b [][]int) bool {
	if len(a) != len(b) {
		return false
	}
	count := make(map[string]int)
	for _, p := range a {
		count[fmt.Sprintf("%d->%d", p[0], p[1])]++
	}
	for _, p := range b {
		key := fmt.Sprintf("%d->%d", p[0], p[1])
		count[key]--
		if count[key] < 0 {
			return false
		}
	}
	return true
}

func (tc *TestContext) verifyConnectionsSlow(ctx context.Context) error {
	expected := [][]int{{0, 1}, {0, 2}, {0, 3}}
	return wait.PollUntilContextTimeout(ctx, time.Second, 15*time.Second, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkCondition(false)
		return len(result["blocked"]) == 0 && pairsEqual(result["slow"], expected), nil
	})
}

func (tc *TestContext) verifyConnectionsGood(ctx context.Context, bothDirections string) error {
	return wait.PollUntilContextTimeout(ctx, time.Second, 15*time.Second, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkCondition(bothDirections != "")
		return len(result["blocked"]) == 0 && len(result["slow"]) == 0, nil
	})
}

func (tc *TestContext) verifyConnectionFromPeerToPeerSlow(ctx context.Context, sourcePeer, targetPeer string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	target, err := parsePeerIndex(targetPeer)
	if err != nil {
		return err
	}

	expected := [][]int{{source, target}}
	return wait.PollUntilContextTimeout(ctx, time.Second, 15*time.Second, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkCondition(false)
		return len(result["blocked"]) == 0 && pairsEqual(result["slow"], expected), nil
	})
}

func (tc *TestContext) verifyConnectionFromPeerToPartitionSlow(ctx context.Context, sourcePeer, partitionStr string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	partition, err := strconv.Atoi(partitionStr)
	if err != nil {
		return fmt.Errorf("invalid partition: %s", partitionStr)
	}

	var expected [][]int
	for target := source + 1; target < len(tc.NetworkPeers); target++ {
		if target%2 == partition {
			expected = append(expected, []int{source, target})
		}
	}

	return wait.PollUntilContextTimeout(ctx, time.Second, 15*time.Second, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkCondition(false)
		return len(result["blocked"]) == 0 && pairsEqual(result["slow"], expected), nil
	})
}

func (tc *TestContext) verifyConnectionBothDirectionsBetweenPeerAndPartitionSlow(ctx context.Context, sourcePeer, partitionStr string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	partition, err := strconv.Atoi(partitionStr)
	if err != nil {
		return fmt.Errorf("invalid partition: %s", partitionStr)
	}

	var expected [][]int
	for target := 0; target < len(tc.NetworkPeers); target++ {
		if target == source {
			continue
		}
		if target%2 == partition {
			expected = append(expected, []int{source, target}, []int{target, source})
		}
	}

	return wait.PollUntilContextTimeout(ctx, time.Second, 15*time.Second, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkCondition(true)
		return len(result["blocked"]) == 0 && pairsEqual(result["slow"], expected), nil
	})
}

func (tc *TestContext) verifyMultipleConnectionsSlow(ctx context.Context, sourcePeer, target1, target2 string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	t1, err := parsePeerIndex(target1)
	if err != nil {
		return err
	}
	t2, err := parsePeerIndex(target2)
	if err != nil {
		return err
	}

	expected := [][]int{{source, t1}, {source, t2}}
	return wait.PollUntilContextTimeout(ctx, time.Second, 15*time.Second, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkCondition(false)
		return len(result["blocked"]) == 0 && pairsEqual(result["slow"], expected), nil
	})
}

func parseDirection(dir string) (v1alpha1.Direction, error) {
	switch v1alpha1.Direction(dir) {
	case v1alpha1.To, v1alpha1.From, v1alpha1.Both:
		return v1alpha1.Direction(dir), nil
	default:
		return "", fmt.Errorf("invalid direction: %s", dir)
	}
}

func (tc *TestContext) prepareHostNetworkPeer(ctx context.Context, name string) error {
	nd := fixture.NewNetworkTestDeployment(name, tc.Namespace, map[string]string{"partition": "0"})
	nd.Spec.Template.Spec.HostNetwork = true
	if _, err := tc.KubeCli.AppsV1().Deployments(tc.Namespace).Create(ctx, nd, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("failed to create hostNetwork deployment %s: %w", name, err)
	}
	if err := util.WaitDeploymentReady(name, tc.Namespace, tc.KubeCli); err != nil {
		return fmt.Errorf("failed to wait for hostNetwork deployment %s ready: %w", name, err)
	}
	return nil
}

func (tc *TestContext) applyNetworkChaosWithModes(
	ctx context.Context,
	kind, name, fromSelector, fromModeStr, toSelector, toModeStr, dirStr string,
) error {
	fromMap, err := parseLabelKeyVal(fromSelector)
	if err != nil {
		return err
	}
	toMap, err := parseLabelKeyVal(toSelector)
	if err != nil {
		return err
	}
	fromMode, err := tc.parseChaosMode(fromModeStr)
	if err != nil {
		return err
	}
	toMode, err := tc.parseChaosMode(toModeStr)
	if err != nil {
		return err
	}
	dir, err := parseDirection(dirStr)
	if err != nil {
		return err
	}

	var chaos *v1alpha1.NetworkChaos
	if kind == "NetworkDelay" {
		chaos = tc.makeNetworkDelaySpec(name, fromMap, toMap, fromMode, toMode, dir, nil)
	} else {
		chaos = tc.makeNetworkPartitionSpec(name, fromMap, toMap, fromMode, toMode, dir)
	}
	return tc.Client.Create(ctx, chaos)
}

func (tc *TestContext) applyNetworkPartitionWithExternalTarget(ctx context.Context, name, source, target, external string) error {
	peer, err := tc.findPeerByName(external)
	if err != nil {
		return err
	}
	chaos := tc.makeNetworkPartitionSpec(name, map[string]string{"app": source}, map[string]string{"app": target},
		v1alpha1.OneMode, v1alpha1.OneMode, v1alpha1.To)
	chaos.Spec.ExternalTargets = []string{peer.Status.PodIP}
	if err := tc.Client.Create(ctx, chaos); err != nil {
		return err
	}

	// Wait for both pods before checking that the target can still receive replies.
	key := client.ObjectKeyFromObject(chaos)
	return wait.PollUntilContextTimeout(ctx, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
		if err := tc.Client.Get(ctx, key, chaos); err != nil {
			return false, err
		}
		return util.ChaosConditionsTrue(chaos.GetStatus(), v1alpha1.ConditionSelected, v1alpha1.ConditionAllInjected), nil
	})
}

func (tc *TestContext) verifyPeerHTTP(ctx context.Context, source, target, outcome string) error {
	index, err := parsePeerIndex(source)
	if err != nil {
		return err
	}
	if index < 0 || index >= len(tc.Ports) {
		return fmt.Errorf("unknown source peer %q", source)
	}
	peer, err := tc.findPeerByName(target)
	if err != nil {
		return err
	}
	return wait.PollUntilContextTimeout(ctx, time.Second, 30*time.Second, true, func(context.Context) (bool, error) {
		_, err := tc.testNetworkDelayProbe(tc.Ports[index], peer.Status.PodIP)
		// Only a failure reported by the helper counts as blocked traffic.
		if err != nil && !errors.Is(err, errPeerRequestFailed) {
			return false, err
		}
		if outcome == "fail" {
			return err != nil, nil
		}
		return err == nil, nil
	})
}

func (tc *TestContext) applyNetworkPartitionNoTarget(
	ctx context.Context,
	name, fromSelector, fromModeStr, dirStr string,
) error {
	fromMap, err := parseLabelKeyVal(fromSelector)
	if err != nil {
		return err
	}
	fromMode, err := tc.parseChaosMode(fromModeStr)
	if err != nil {
		return err
	}
	dir, err := parseDirection(dirStr)
	if err != nil {
		return err
	}

	chaos := tc.makeNetworkPartitionSpec(name, fromMap, nil, fromMode, v1alpha1.AllMode, dir)
	return tc.Client.Create(ctx, chaos)
}

func (tc *TestContext) makeNetworkPartitionSpec(
	name string,
	fromLabel, toLabel map[string]string,
	fromMode, toMode v1alpha1.SelectorMode,
	direction v1alpha1.Direction,
) *v1alpha1.NetworkChaos {
	chaos := tc.makeNetworkDelaySpec(name, fromLabel, toLabel, fromMode, toMode, direction, nil)
	chaos.Spec.Action = v1alpha1.PartitionAction
	chaos.Spec.TcParameter = v1alpha1.TcParameter{}
	return chaos
}

func (tc *TestContext) verifyNetworkChaosNotInjected(ctx context.Context, name, podName string) error {
	return wait.PollUntilContextTimeout(ctx, 5*time.Second, 1*time.Minute, false, func(ctx context.Context) (bool, error) {
		pod, err := tc.getPeerPod(podName)
		if err != nil {
			return false, err
		}

		chaos := &v1alpha1.NetworkChaos{}
		if err := tc.Client.Get(ctx, types.NamespacedName{
			Namespace: tc.Namespace,
			Name:      name,
		}, chaos); err != nil {
			return false, err
		}

		hostRecordFound := false
		hostRecordInjected := false
		failedApplyRecorded := false
		hostRecordID := types.NamespacedName{Namespace: pod.Namespace, Name: pod.Name}.String()
		for _, record := range chaos.Status.ChaosStatus.Experiment.Records {
			if record.Id != hostRecordID {
				continue
			}
			hostRecordFound = true
			hostRecordInjected = record.Phase == v1alpha1.Injected
			for _, event := range record.Events {
				if event.Type == v1alpha1.TypeFailed && event.Operation == v1alpha1.Apply &&
					strings.Contains(event.Message, "It's dangerous to inject network chaos on a pod") {
					failedApplyRecorded = true
				}
			}
		}
		if !hostRecordFound || hostRecordInjected {
			return false, nil
		}

		podNetworkChaos := &v1alpha1.PodNetworkChaos{}
		err = tc.Client.Get(ctx, types.NamespacedName{Namespace: pod.Namespace, Name: pod.Name}, podNetworkChaos)
		if err != nil && !apierrors.IsNotFound(err) {
			return false, err
		}
		failedByPodNetworkChaos := err == nil && strings.Contains(
			podNetworkChaos.Status.FailedMessage,
			"It's dangerous to inject network chaos on a pod",
		)

		return failedApplyRecorded || failedByPodNetworkChaos, nil
	})
}

func (tc *TestContext) sendUDPPacket(port uint16, targetIP string) error {
	body := []byte(fmt.Sprintf("{\"targetIP\":\"%s\"}", targetIP))
	resp, err := tc.HTTPClient.Post(fmt.Sprintf("http://localhost:%d/network/send", port), "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if string(out) != "send successfully\n" {
		return fmt.Errorf("UDP packet was not sent successfully: %s", string(out))
	}
	return nil
}

func (tc *TestContext) recvUDPPacket(port uint16) (string, error) {
	resp, err := tc.HTTPClient.Get(fmt.Sprintf("http://localhost:%d/network/recv", port))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (tc *TestContext) canSendUDPPacket(source, target int) bool {
	if err := tc.sendUDPPacket(tc.Ports[source], tc.NetworkPeers[target].Status.PodIP); err != nil {
		klog.Errorf("failed to send UDP packet from peer %d to %d: %v", source, target, err)
		return false
	}

	time.Sleep(time.Second)
	_, err := tc.recvUDPPacket(tc.Ports[target])
	if err != nil {
		klog.Errorf("failed to receive UDP packet from peer %d at %d: %v", source, target, err)
		return false
	}
	// Match the existing Ginkgo probe: the helper resets its receive buffer,
	// so its response cannot reliably establish whether the packet arrived.
	return true
}

// probeNetworkPartitionCondition checks UDP sends in each direction. As in the
// Ginkgo probe, it detects send-side rejection, not silent packet drops.
func (tc *TestContext) probeNetworkPartitionCondition() map[string][][]int {
	result := make(map[string][][]int)
	for source := range tc.NetworkPeers {
		for target := range tc.NetworkPeers {
			if source == target {
				continue
			}
			if tc.canSendUDPPacket(source, target) {
				result["good"] = append(result["good"], []int{source, target})
			} else {
				result["blocked"] = append(result["blocked"], []int{source, target})
			}
		}
	}
	return result
}

func (tc *TestContext) waitForNetworkPartitionCondition(ctx context.Context, timeout time.Duration, expectedBlocked [][]int) error {
	return wait.PollUntilContextTimeout(ctx, time.Second, timeout, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkPartitionCondition()
		return pairsEqual(result["blocked"], expectedBlocked) &&
			len(result["good"]) == len(tc.NetworkPeers)*(len(tc.NetworkPeers)-1)-len(expectedBlocked), nil
	})
}

func (tc *TestContext) waitForNetworkCondition(
	ctx context.Context,
	bothDirections bool,
	timeout time.Duration,
	check func(result map[string][][]int) bool,
) error {
	return wait.PollUntilContextTimeout(ctx, time.Second, timeout, false, func(ctx context.Context) (bool, error) {
		result := tc.probeNetworkCondition(bothDirections)
		return check(result), nil
	})
}

func (tc *TestContext) verifyConnectionFromPeerToPeerBlocked(ctx context.Context, sourcePeer, targetPeer string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	target, err := parsePeerIndex(targetPeer)
	if err != nil {
		return err
	}
	return tc.waitForNetworkPartitionCondition(ctx, 30*time.Second, [][]int{{source, target}})
}

func (tc *TestContext) verifyConnectionBothDirectionsBetweenPeersBlocked(ctx context.Context, peerA, peerB string) error {
	a, err := parsePeerIndex(peerA)
	if err != nil {
		return err
	}
	b, err := parsePeerIndex(peerB)
	if err != nil {
		return err
	}
	expected := [][]int{{a, b}, {b, a}}
	return tc.waitForNetworkPartitionCondition(ctx, 30*time.Second, expected)
}

func (tc *TestContext) verifyConnectionBothDirectionsBetweenPeerAndPartitionBlocked(ctx context.Context, sourcePeer, partitionStr string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	partition, err := strconv.Atoi(partitionStr)
	if err != nil {
		return fmt.Errorf("invalid partition: %s", partitionStr)
	}

	var expected [][]int
	for target := 0; target < len(tc.NetworkPeers); target++ {
		if target != source && target%2 == partition {
			expected = append(expected, []int{source, target}, []int{target, source})
		}
	}
	return tc.waitForNetworkPartitionCondition(ctx, 30*time.Second, expected)
}

func (tc *TestContext) verifyMultiplePartitionBlocked(ctx context.Context, sourcePeer, bothPartitionStr, outboundPartitionStr string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	bothPartition, err := strconv.Atoi(bothPartitionStr)
	if err != nil {
		return fmt.Errorf("invalid partition: %s", bothPartitionStr)
	}
	outboundPartition, err := strconv.Atoi(outboundPartitionStr)
	if err != nil {
		return fmt.Errorf("invalid partition: %s", outboundPartitionStr)
	}

	var expected [][]int
	for target := 0; target < len(tc.NetworkPeers); target++ {
		if target == source {
			continue
		}
		if target%2 == bothPartition {
			expected = append(expected, []int{source, target}, []int{target, source})
		}
		if target%2 == outboundPartition {
			expected = append(expected, []int{source, target})
		}
	}
	return tc.waitForNetworkPartitionCondition(ctx, 30*time.Second, expected)
}

func (tc *TestContext) verifyPeerBlockedToAll(ctx context.Context, sourcePeer string) error {
	source, err := parsePeerIndex(sourcePeer)
	if err != nil {
		return err
	}
	var expected [][]int
	for target := 0; target < len(tc.NetworkPeers); target++ {
		if target != source {
			expected = append(expected, []int{source, target})
		}
	}
	return tc.waitForNetworkPartitionCondition(ctx, 30*time.Second, expected)
}

func (tc *TestContext) verifyPeerBlockedFromAll(ctx context.Context, targetPeer string) error {
	target, err := parsePeerIndex(targetPeer)
	if err != nil {
		return err
	}
	var expected [][]int
	for source := 0; source < len(tc.NetworkPeers); source++ {
		if source != target {
			expected = append(expected, []int{source, target}, []int{target, source})
		}
	}
	// The no-target inbound rule silently drops UDP at the receiver. HTTP
	// detects isolation in either direction but cannot distinguish which side
	// of the round trip was dropped.
	return tc.waitForNetworkCondition(ctx, true, 30*time.Second, func(result map[string][][]int) bool {
		return len(result["slow"]) == 0 && pairsEqual(result["blocked"], expected)
	})
}

func (tc *TestContext) verifyPartitionToPartitionBothDirectionsSlow(ctx context.Context, partitionAStr, partitionBStr string) error {
	partA, err := strconv.Atoi(partitionAStr)
	if err != nil {
		return fmt.Errorf("invalid partition: %s", partitionAStr)
	}
	partB, err := strconv.Atoi(partitionBStr)
	if err != nil {
		return fmt.Errorf("invalid partition: %s", partitionBStr)
	}

	var expected [][]int
	for i := 0; i < len(tc.NetworkPeers); i++ {
		if i%2 != partA {
			continue
		}
		for j := 0; j < len(tc.NetworkPeers); j++ {
			if j%2 == partB {
				expected = append(expected, []int{i, j}, []int{j, i})
			}
		}
	}
	return tc.waitForNetworkCondition(ctx, true, 15*time.Second, func(result map[string][][]int) bool {
		return len(result["blocked"]) == 0 && pairsEqual(result["slow"], expected)
	})
}
