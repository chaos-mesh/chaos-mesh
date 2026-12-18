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
webhook.apiversion is used to take care compatibility with admissionregistration.k8s.io api groups

When using this template, it requires the top-level scope
*/}}
{{- define "webhook.apiVersion" -}}
  {{- $webhookApiVersion := "v1beta1" -}}
  {{- if .Capabilities.APIVersions.Has "admissionregistration.k8s.io/v1" -}}
    {{- $webhookApiVersion = "v1" -}}
  {{- end -}}
  {{- printf "admissionregistration.k8s.io/%s" $webhookApiVersion -}}
{{- end -}}

{{/*
chaosmesh.selfSignedCABundleCertPEM is the self-signed CA to:
- sign the certification keyparing used by chaos-daemon mTLS
- sign the certification keyparing used by webhook server (if the user does not provide one)
*/}}
{{- define "chaosmesh.selfSignedCABundleCertPEM" -}}
  {{- if not .selfSignedCAKeypair -}}
    {{- $_ := set . "caExpiresAt" (now | dateModify "43800h" | unixEpoch) -}}
    {{- $_ := set . "selfSignedCAKeypair" (genCA "chaos-mesh-ca" 1825) -}}
  {{- end -}}
  {{- .selfSignedCAKeypair.Cert -}}
{{- end -}}

{{- define "webhook.caBundleCertPEM" -}}
  {{- if .Values.webhook.caBundlePEM -}}
    {{- trim .Values.webhook.caBundlePEM -}}
  {{- else -}}
    {{- include "chaosmesh.selfSignedCABundleCertPEM" . -}}
  {{- end -}}
{{- end -}}

{{/*
webhook.certPEM is the cert of certification used by validating/mutating admission webhook server.
Like generating CA, it would use .webhookTLSKeypair as the place to store the generated keypair, it is actually kind of dirty work to prevent generating keypair with multiple times.

When using this template, it requires the top-level scope
*/}}
{{- define "webhook.certPEM" -}}
  {{- if .Values.webhook.crtPEM -}}
    {{- trim .Values.webhook.crtPEM -}}
  {{- else -}}
    {{- /* FIXME: Duplicated codes with named template "webhook.keyPEM" because of no way to nested named template.*/ -}}
    {{- /* webhookName would be the FQDN of in-cluster service chaos-mesh.*/ -}}
    {{- $webhookName := printf "%s.%s.svc" (include "chaos-mesh.svc" .) .Release.Namespace }}
    {{- $webhookCA := required "self-signed CA keypair is requried" .selfSignedCAKeypair -}}
    {{- /* Generate cert keypair for webhook with 5 years validity duration. */ -}}
    {{- $webhookServerTLSKeypair := .webhookTLSKeypair | default (genSignedCert $webhookName nil (list $webhookName) 1825 $webhookCA) }}
    {{- $_ := set . "webhookTLSKeypair" $webhookServerTLSKeypair -}}
    {{- $webhookServerTLSKeypair.Cert -}}
  {{- end -}}
{{- end -}}

{{/*
webhook.keyPEM is the key of certification used by validating/mutating admission webhook server.
Like generating CA, it would use .webhookTLSKeypair as the place to store the generated keypair, it is actually kind of dirty work to prevent generating keypair with multiple times.

When using this template, it requires the top-level scope
*/}}
{{- define "webhook.keyPEM" -}}
  {{- if .Values.webhook.keyPEM -}}
    {{ trim .Values.webhook.keyPEM }}
  {{- else -}}
    {{- /* FIXME: Duplicated codes with named template "webhook.keyPEM" because of no way to nested named template.*/ -}}
    {{- /* webhookName would be the FQDN of in-cluster service chaos-mesh.*/ -}}
    {{- $webhookName := printf "%s.%s.svc" (include "chaos-mesh.svc" .) .Release.Namespace -}}
    {{- $webhookCA := required "self-signed CA keypair is requried" .selfSignedCAKeypair -}}
    {{- /* Generate cert key pair for webhook with 5 years validity duration. */ -}}
    {{- $webhookServerTLSKeypair := .webhookTLSKeypair | default (genSignedCert $webhookName nil (list $webhookName) 1825 $webhookCA) -}}
    {{- $_ := set . "webhookTLSKeypair" $webhookServerTLSKeypair -}}
    {{- $webhookServerTLSKeypair.Key -}}
  {{- end -}}
{{- end -}}
