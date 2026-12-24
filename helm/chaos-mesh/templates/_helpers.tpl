{{/*
Copyright Chaos Mesh Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/}}

{{/*
Handle env variables.

TODO: in the future, we would like to use the k8s-like format for defining environment variables.
So the `envFollowKubernetesPattern` will become to `env`.
And the original way of writing env will be removed.
Ref: https://github.com/chaos-mesh/chaos-mesh/pull/2955.
*/}}
{{- define "chaos-mesh.helpers.listEnvVars" -}}
{{- with .envFollowKubernetesPattern }}
{{ toYaml . }}
{{- end }}
{{- range $key, $val := .env }}
- name: {{ $key | upper }}
  value: {{ $val | quote }}
{{- end }}
{{- end }}

{{/*
Expand the name of the chart.
*/}}
{{- define "chaos-mesh.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "chaos-mesh.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "chaos-mesh.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Generate basic labels */}}
{{- define "chaos-mesh.labels" -}}
helm.sh/chart: {{ include "chaos-mesh.chart" . }}
app.kubernetes.io/name: {{ template "chaos-mesh.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: {{ template "chaos-mesh.name" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion }}
{{- if .Values.customLabels }}
{{ toYaml .Values.customLabels }}
{{- end }}
{{- end }}

{{/*
Specify default selectors
*/}}
{{- define "chaos-mesh.selectors" -}}
app.kubernetes.io/name: {{ template "chaos-mesh.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Define the svc's name
*/}}
{{- define "chaos-mesh.svc" -}}
{{- printf "chaos-mesh-controller-manager" -}}
{{- end -}}

{{/*
Define the chaos-daemon svc's name
*/}}
{{- define "chaos-daemon.svc" -}}
{{- printf "chaos-daemon" -}}
{{- end -}}

{{/*
Define the chaos-dashboard svc's name
*/}}
{{- define "chaos-dashboard.svc" -}}
{{- printf "chaos-dashboard" -}}
{{- end -}}

{{/*
Define the secret's name of certs
*/}}
{{- define "chaos-mesh.webhook.certs" -}}
{{- printf "chaos-mesh-webhook-certs" -}}
{{- end -}}

{{- define "chaos-mesh.daemon.certs" -}}
{{- .Values.chaosDaemon.mtls.existingServerSecret | default "chaos-mesh-daemon-certs" -}}
{{- end -}}

{{- define "chaos-mesh.daemon-client.certs" -}}
{{- .Values.chaosDaemon.mtls.existingClientSecret | default "chaos-mesh-daemon-client-certs" -}}
{{- end -}}

{{- define "chaos-mesh.chaosd-client.certs" -}}
{{- printf "chaos-mesh-chaosd-client-certs" -}}
{{- end -}}

{{/*
Define the MutatingWebhookConfiguration's name
*/}}
{{- define "chaos-mesh.mutation" -}}
{{- printf "chaos-mesh-mutation" -}}
{{- end -}}

{{/*
Define the ValidationWebhookConfiguration's name
*/}}
{{- define "chaos-mesh.validation" -}}
{{- printf "chaos-mesh-validation" -}}
{{- end -}}

{{/*
Define the webhook's name
*/}}
{{- define "chaos-mesh.webhook" -}}
{{- printf "admission-webhook.chaos-mesh.org" -}}
{{- end -}}

{{/*Define the image for chaos-controller-manager*/}}
{{- define "chaos-controller-manager.image" -}}
{{ .Values.controllerManager.image.registry | default .Values.images.registry }}/{{ .Values.controllerManager.image.repository }}:{{ .Values.controllerManager.image.tag | default .Values.images.tag }}
{{- end -}}

{{/*Define the image for chaos-daemon*/}}
{{- define "chaos-daemon.image" -}}
{{ .Values.chaosDaemon.image.registry | default .Values.images.registry }}/{{ .Values.chaosDaemon.image.repository }}:{{ .Values.chaosDaemon.image.tag | default .Values.images.tag }}
{{- end -}}

{{/*Define the image for chaos-dashboard*/}}
{{- define "chaos-dashboard.image" -}}
{{ .Values.dashboard.image.registry | default .Values.images.registry }}/{{ .Values.dashboard.image.repository }}:{{ .Values.dashboard.image.tag | default .Values.images.tag }}
{{- end -}}

{{/*Define the image for chaos-kernel*/}}
{{- define "chaos-kernel.image" -}}
{{ .Values.bpfki.image.registry | default .Values.images.registry }}/{{ .Values.bpfki.image.repository }}:{{ .Values.bpfki.image.tag | default .Values.images.tag }}
{{- end -}}

{{/*Define the image for chaos-dlv*/}}
{{- define "chaos-dlv.image" -}}
{{ .Values.chaosDlv.image.registry | default .Values.images.registry }}/{{ .Values.chaosDlv.image.repository }}:{{ .Values.chaosDlv.image.tag | default .Values.images.tag }}
{{- end -}}

{{/*Define the image for chaos-dns*/}}
{{- define "chaos-dns.image" -}}
{{ .Values.dnsServer.image.registry | default .Values.images.registry }}/{{ .Values.dnsServer.image.repository }}:{{ .Values.dnsServer.image.tag | default .Values.images.tag }}
{{- end -}}

{{/*Return the appropriate apiVersion for ingress*/}}
{{- define "chaos-dashboard.ingress.apiVersion" -}}
{{- if .Values.dashboard.ingress.apiVersionOverrides -}}
{{- print .Values.dashboard.ingress.apiVersionOverrides -}}
{{- else if .Capabilities.APIVersions.Has "networking.k8s.io/v1/Ingress" -}}
{{- print "networking.k8s.io/v1" -}}
{{- else if .Capabilities.APIVersions.Has "networking.k8s.io/v1beta1/Ingress" -}}
{{- print "networking.k8s.io/v1beta1" -}}
{{- else -}}
{{- print "extensions/v1beta1" -}}
{{- end -}}
{{- end -}}

{{/*Define the socket path for chaos-daemon*/}}
{{- define "chaos-daemon.socket-path" -}}
{{- if .Values.chaosDaemon.socketPath -}}
  {{- .Values.chaosDaemon.socketPath | dir -}}
{{- else if .Values.chaosDaemon.socketDir -}}
  {{- .Values.chaosDaemon.socketDir -}}
{{- else -}}
  {{- if eq .Values.chaosDaemon.runtime "docker" -}}
  /var/run
  {{- else if eq .Values.chaosDaemon.runtime "containerd" -}}
  /run/containerd
  {{- else if eq .Values.chaosDaemon.runtime "crio" -}}
  /var/run/crio
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
Renders a complete tree, even values that contains template.
*/}}
{{- define "chaos-mesh.render" -}}
  {{- if typeIs "string" .value }}
    {{- tpl .value .context }}
  {{ else }}
    {{- tpl (.value | toYaml) .context }}
  {{- end }}
{{- end -}}

{{/*
Define resource requirements for chaos-daemon based on resource profile
Resource profiles provide a baseline, and custom resources can override specific fields
*/}}
{{- define "chaos-daemon.resources" -}}
{{- $profile := dict -}}
{{- if eq .Values.chaosDaemon.resourceProfile "light" -}}
  {{- $profile = dict "requests" (dict "cpu" "100m" "memory" "256Mi") -}}
{{- else if eq .Values.chaosDaemon.resourceProfile "standard" -}}
  {{- $profile = dict "requests" (dict "cpu" "250m" "memory" "512Mi") -}}
{{- else if eq .Values.chaosDaemon.resourceProfile "intensive" -}}
  {{- $profile = dict "requests" (dict "cpu" "500m" "memory" "1Gi") "limits" (dict "cpu" "1000m" "memory" "2Gi") -}}
{{- else if .Values.chaosDaemon.resourceProfile -}}
  {{- fail (printf "Invalid resourceProfile '%s'. Valid values are: light, standard, intensive" .Values.chaosDaemon.resourceProfile) -}}
{{- end -}}
{{- $merged := deepCopy $profile | mustMerge (.Values.chaosDaemon.resources | default dict) -}}
{{- if $merged -}}
{{ toYaml $merged }}
{{- end -}}
{{- end -}}

{{/* Keep the legacy single namespace separate from an explicit injection policy. */}}
{{- define "chaos-mesh.namespaceScope" -}}
{{- $scope := .Values.namespaceScope | default dict -}}
{{- if and (eq $scope.managedNamespaces nil) (eq $scope.injectionNamespaces nil) -}}
  {{- dict "managedNamespaces" (list .Values.controllerManager.targetNamespace) | toJson -}}
{{- else -}}
  {{- if .Values.clusterScoped -}}
    {{- fail "namespaceScope requires clusterScoped=false" -}}
  {{- end -}}
  {{- if not $scope.managedNamespaces -}}
    {{- fail "namespaceScope.managedNamespaces must contain at least one namespace" -}}
  {{- end -}}
  {{- range $ns := $scope.managedNamespaces -}}
    {{- if or (gt (len $ns) 63) (not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" $ns)) -}}
      {{- fail (printf "Invalid namespace in namespaceScope.managedNamespaces: %q" $ns) -}}
    {{- end -}}
  {{- end -}}
  {{- $injection := $scope.injectionNamespaces -}}
  {{- if eq $injection nil -}}
    {{- $injection = $scope.managedNamespaces -}}
  {{- end -}}
  {{- range $ns := $injection -}}
    {{- if not (has $ns $scope.managedNamespaces) -}}
      {{- fail (printf "namespaceScope.injectionNamespaces must be a subset of namespaceScope.managedNamespaces: %s" $ns) -}}
    {{- end -}}
  {{- end -}}
  {{- dict "managedNamespaces" $scope.managedNamespaces "injectionNamespaces" $injection | toJson -}}
{{- end -}}
{{- end -}}
