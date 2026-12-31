# Copyright 2026 Chaos Mesh Authors.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
# http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#

@networkchaos
Feature: NetworkChaos Simulation

  Scenario: NetworkDelay without target
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkDelay" chaos named "network-delay" is applied on pods with label "app=network-peer-0"
    Then the network condition between peers should eventually be slow
    When the network chaos "network-delay" is deleted
    Then the network condition between peers should eventually recover

  Scenario: NetworkDelay with target
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkDelay" chaos named "network-delay" with target "app=network-peer-1" is applied on pods with label "app=network-peer-0"
    Then the network condition from "network-peer-0" to "network-peer-1" should eventually be slow
    When the network chaos "network-delay" is deleted
    Then the network condition between peers should eventually recover

  Scenario: NetworkDelay with target partition
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkDelay" chaos named "network-delay" with target partition "partition=0" is applied on pods with label "app=network-peer-0"
    Then the network condition from "network-peer-0" to partition "0" should eventually be slow
    When the network chaos "network-delay" is deleted
    Then the network condition between peers should eventually recover

  Scenario: NetworkDelay with both directions
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkDelay" chaos named "network-delay" with target partition "partition=0" in both directions is applied on pods with label "app=network-peer-0"
    Then the network condition in both directions between "network-peer-0" and partition "0" should eventually be slow
    When the network chaos "network-delay" is deleted
    Then the network condition between peers should eventually recover in both directions

  Scenario: NetworkDelay with single external target
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkDelay" chaos named "external-delay" with single external target "network-peer-1" is applied on pods with label "app=network-peer-0"
    Then the network condition from "network-peer-0" to "network-peer-1" should eventually be slow
    When the network chaos "external-delay" is deleted
    Then the network condition between peers should eventually recover

  Scenario: NetworkDelay with multiple external targets
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkDelay" chaos named "external-delay" with external targets "network-peer-1" and "network-peer-2" is applied on pods with label "app=network-peer-0"
    Then the network condition from "network-peer-0" to "network-peer-1" and "network-peer-2" should eventually be slow
    When the network chaos "external-delay" is deleted
    Then the network condition between peers should eventually recover

  Scenario: ForbidHostNetwork
    Given a namespace is prepared
    And 4 network peers are running
    And a network peer deployment named "network-peer-4" using hostNetwork is running
    When a "NetworkPartition" chaos named "network-chaos-1" from "app=network-peer-4" (mode "one") to "app=network-peer-1" (mode "one") in direction "to" is applied
    Then the network chaos "network-chaos-1" should not inject into "network-peer-4"

  Scenario: NetworkPartition leaves traffic between the target pod and external target intact
    Given a namespace is prepared
    And 4 network peers are running
    When a network partition named "mixed-targets" from "network-peer-0" to "network-peer-1" and external target "network-peer-2" is applied
    Then HTTP requests from "network-peer-0" to "network-peer-1" should fail
    And HTTP requests from "network-peer-0" to "network-peer-2" should fail
    And HTTP requests from "network-peer-1" to "network-peer-2" should succeed
    And HTTP requests from "network-peer-0" to "network-peer-3" should succeed
    When the network chaos "mixed-targets" is deleted
    Then the network condition between peers should eventually recover

  Scenario: NetworkPartition basic and direction tests
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkPartition" chaos named "partition-to" from "app=network-peer-0" (mode "one") to "app=network-peer-1" (mode "one") in direction "to" is applied
    Then the network condition from "network-peer-0" to "network-peer-1" should eventually be blocked
    When the network chaos "partition-to" is deleted
    Then the network condition between peers should eventually recover
    When a "NetworkPartition" chaos named "partition-both" from "app=network-peer-0" (mode "one") to "app=network-peer-1" (mode "one") in direction "both" is applied
    Then the network condition in both directions between "network-peer-0" and "network-peer-1" should eventually be blocked
    When the network chaos "partition-both" is deleted
    Then the network condition between peers should eventually recover in both directions
    When a "NetworkPartition" chaos named "partition-from" from "app=network-peer-0" (mode "one") to "app=network-peer-1" (mode "one") in direction "from" is applied
    Then the network condition from "network-peer-1" to "network-peer-0" should eventually be blocked
    When the network chaos "partition-from" is deleted
    Then the network condition between peers should eventually recover

  Scenario: NetworkPartition targeting partition, multiple chaos, and no target
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkPartition" chaos named "partition-target-1" from "app=network-peer-0" (mode "one") to "partition=1" (mode "all") in direction "both" is applied
    Then the network condition in both directions between "network-peer-0" and partition "1" should eventually be blocked
    When the network chaos "partition-target-1" is deleted
    Then the network condition between peers should eventually recover in both directions
    When a "NetworkPartition" chaos named "partition-multi-1" from "app=network-peer-0" (mode "one") to "partition=1" (mode "all") in direction "both" is applied
    And a "NetworkPartition" chaos named "partition-multi-2" from "app=network-peer-0" (mode "one") to "partition=0" (mode "all") in direction "to" is applied
    Then the network condition for "network-peer-0" with partition "1" in both directions and partition "0" outbound should eventually be blocked
    When the network chaos "partition-multi-1" is deleted
    And the network chaos "partition-multi-2" is deleted
    Then the network condition between peers should eventually recover in both directions
    When a "NetworkPartition" chaos named "partition-notarget-to" on "app=network-peer-0" (mode "one") in direction "to" is applied
    Then the network condition from "network-peer-0" to all other peers should eventually be blocked
    When the network chaos "partition-notarget-to" is deleted
    Then the network condition between peers should eventually recover
    When a "NetworkPartition" chaos named "partition-notarget-from" on "app=network-peer-0" (mode "one") in direction "from" is applied
    Then the network condition from all other peers to "network-peer-0" should eventually be blocked
    When the network chaos "partition-notarget-from" is deleted
    Then the network condition between peers should eventually recover in both directions

  Scenario: PeersCrossover with direction both
    Given a namespace is prepared
    And 4 network peers are running
    When a "NetworkDelay" chaos named "network-chaos-1" from "partition=0" (mode "all") to "partition=1" (mode "all") in direction "both" is applied
    Then the network condition in both directions between partition "0" and partition "1" should eventually be slow
    When the network chaos "network-chaos-1" is deleted
    Then the network condition between peers should eventually recover in both directions
