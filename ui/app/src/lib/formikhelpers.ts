/*
 * Copyright 2021 Chaos Mesh Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 */
import { templateTypeToFieldName } from '@/api/zz_generated.frontend.chaos-mesh'
import type { V1alpha1PhysicalMachineSelectorSpec, V1alpha1PodSelectorSpec } from '@/openapi/index.schemas'
import type { Env } from '@/zustand/experiment'
import { Template } from '@/zustand/workflow'
import yaml from 'js-yaml'
import _ from 'lodash'

import { Experiment, ExperimentKind, Frame, Scope } from '@/components/NewExperiment/types'
import basicData from '@/components/NewExperimentNext/data/basic'
import type { WorkflowBasic } from '@/components/NewWorkflowNext/SubmitWorkflow'
import { ScheduleSpecific } from '@/components/Schedule/types'

import { arrToObjBySep, objToArrBySep, sanitize } from './utils'

export function parsePodsOrPhysicalMachines(data: string[]) {
  return data.reduce(
    (acc, d) => {
      const [namespace, name] = d.split(':')

      if (acc.hasOwnProperty(namespace)) {
        acc[namespace].push(name)
      } else {
        acc[namespace] = [name]
      }

      return acc
    },
    {} as Record<string, string[]>,
  )
}

export function parseSubmit<K extends ExperimentKind>(
  env: Env,
  _kind: K,
  e: Experiment<Exclude<K, 'Schedule'>>,
  options: {
    inSchedule?: boolean
  },
) {
  const kind = env === 'k8s' ? _kind : 'PhysicalMachineChaos'
  const values: typeof e = JSON.parse(JSON.stringify(e))
  let { metadata, spec } = values

  // Set default namespace when it's not present.
  if (!metadata.namespace) {
    metadata.namespace = env === 'k8s' ? spec.selector.namespaces[0] : 'default'
  }

  if (metadata.labels?.length) {
    metadata.labels = arrToObjBySep(metadata.labels, ':', { removeAllSpaces: true }) as any
  } else {
    delete metadata.labels
  }

  if (metadata.annotations?.length) {
    metadata.annotations = arrToObjBySep(metadata.annotations, ':', { removeAllSpaces: true }) as any
  } else {
    delete metadata.annotations
  }

  function parseSelector(scope: Scope['selector']) {
    if (scope.labelSelectors?.length) {
      scope.labelSelectors = arrToObjBySep(scope.labelSelectors, ':', { removeAllSpaces: true }) as any
    } else {
      delete scope.labelSelectors
    }

    if (scope.annotationSelectors?.length) {
      scope.annotationSelectors = arrToObjBySep(scope.annotationSelectors, ':', { removeAllSpaces: true }) as any
    } else {
      delete scope.annotationSelectors
    }

    // Parse pods if exists.
    if (scope.pods?.length) {
      scope.pods = parsePodsOrPhysicalMachines(scope.pods) as any
    } else {
      delete scope.pods
    }

    // Parse physical machines if exists.
    if (scope.physicalMachines?.length) {
      scope.physicalMachines = parsePodsOrPhysicalMachines(scope.physicalMachines) as any
    } else {
      delete scope.physicalMachines
    }
  }

  if (spec.selector) {
    parseSelector(spec.selector)
  }

  if (env === 'k8s' && kind === 'NetworkChaos') {
    if (!(spec as any).externalTargets?.length) {
      delete (spec as any).externalTargets
    }

    if ((spec as any).target) {
      if ((spec as any).target.mode) {
        parseSelector((spec as any).target.selector)
      } else {
        ;(spec as any).target = undefined
      }
    }
  }

  if (kind === 'StressChaos' && 'stressngStressors' in spec && typeof spec.stressngStressors === 'string') {
    spec.stressngStressors = spec.stressngStressors.trim()
  }

  if (kind === 'IOChaos' && (spec as any).action === 'attrOverride') {
    ;(spec as any).attr = arrToObjBySep((spec as any).attr, ':', { updateVal: (s: string) => parseInt(s, 10) })
  }

  if (kind === 'HTTPChaos') {
    // The form uses key-value strings. Patch entries may repeat the same key.
    const http = spec as any
    function pair(entry: string) {
      const [key, ...value] = entry.split(':')
      return [key.trim(), value.join(':').trim()]
    }

    for (const field of ['request_headers', 'response_headers']) {
      if (http[field]) http[field] = Object.fromEntries(http[field].map(pair))
    }
    for (const field of ['headers', 'queries']) {
      if (http.replace?.[field]) http.replace[field] = Object.fromEntries(http.replace[field].map(pair))
      if (http.patch?.[field]) http.patch[field] = http.patch[field].map(pair)
    }
  }

  let experimentSpec: object = spec
  if (options.inSchedule) {
    const { schedule, historyLimit, concurrencyPolicy, startingDeadlineSeconds, ...rest } =
      spec as unknown as ScheduleSpecific
    const scheduleSpec = {
      schedule,
      historyLimit,
      concurrencyPolicy,
      startingDeadlineSeconds,
      type: kind,
      [templateTypeToFieldName(kind)]: rest,
    }
    experimentSpec = rest
    spec = scheduleSpec as any
  }

  return sanitize(
    {
      apiVersion: 'chaos-mesh.org/v1alpha1',
      kind: options?.inSchedule ? 'Schedule' : kind,
      metadata,
      spec,
    },
    env === 'physic' ? [experimentSpec] : [],
  )
}

export function selectorToForm(selector: V1alpha1PodSelectorSpec & V1alpha1PhysicalMachineSelectorSpec = {}) {
  return {
    ...basicData.spec.selector,
    ...selector,
    labelSelectors: selectorsToArr(selector.labelSelectors ?? {}, ': '),
    annotationSelectors: selectorsToArr(selector.annotationSelectors ?? {}, ': '),
    pods: objToArrBySep(selector.pods ?? {}, ':'),
    physicalMachines: objToArrBySep(selector.physicalMachines ?? {}, ':'),
  }
}

function selectorsToArr(selectors: object, separator: string) {
  return Object.entries(selectors).map(([key, val]) => `${key}${separator}${val}`)
}

function isSchedule(kind: ExperimentKind | 'Schedule') {
  return kind === 'Schedule'
}

function shouldHasSelector(kind: ExperimentKind | 'Schedule') {
  return (
    kind !== 'PhysicalMachineChaos' &&
    kind !== 'AWSChaos' &&
    kind !== 'GCPChaos' &&
    kind !== 'AzureChaos' &&
    kind !== 'Schedule'
  )
}

export function parseYAML(yamlObj: any) {
  let { kind, metadata, spec }: { kind: ExperimentKind; metadata: any; spec: any } = yamlObj

  if (!kind || !metadata || !spec) {
    throw new Error('Fail to parse the YAML file. Please check the kind, metadata, and spec fields.')
  }

  if (shouldHasSelector(kind) && !spec.selector) {
    throw new Error('The required spec.selector field is missing.')
  }

  const basic = {
    metadata: {
      ...metadata,
      labels: metadata.labels ? selectorsToArr(metadata.labels, ':') : [],
      annotations: metadata.annotations ? selectorsToArr(metadata.annotations, ':') : [],
    },
    spec: {},
  }

  function parseBasicSpec(kind: ExperimentKind, spec: Record<string, any>) {
    if (kind === 'AWSChaos' || kind === 'GCPChaos' || kind === 'AzureChaos') {
      return {
        duration: spec.duration ?? '',
      }
    }

    return {
      selector: selectorToForm(spec.selector),
      ...(kind === 'PhysicalMachineChaos' ? { uid: spec.uid, remoteCluster: spec.remoteCluster } : {}),
      mode: spec.mode ?? 'one',
      value: spec.value,
      address: spec.address ?? [],
      duration: spec.duration ?? '',
    }
  }

  if (isSchedule(kind)) {
    const { schedule, historyLimit, concurrencyPolicy, startingDeadlineSeconds, ...rest } =
      spec as unknown as ScheduleSpecific
    const scheduleSpec = {
      schedule,
      historyLimit,
      concurrencyPolicy,
      startingDeadlineSeconds,
    }
    kind = (rest as any).type
    spec = (rest as any)[templateTypeToFieldName(kind)]
    basic.spec = { ...parseBasicSpec(kind, spec), ...scheduleSpec }
  } else {
    basic.spec = parseBasicSpec(kind, spec)
  }

  const env: Env = kind === 'PhysicalMachineChaos' ? 'physic' : 'k8s'

  if (kind === 'NetworkChaos' && spec.target) {
    spec = { ...spec, target: { ...spec.target, selector: selectorToForm(spec.target.selector) } }
  }

  if (kind === 'HTTPChaos') {
    spec = _.cloneDeep(spec)
    for (const field of ['request_headers', 'response_headers']) {
      if (spec[field]) spec[field] = selectorsToArr(spec[field], ': ')
    }
    for (const field of ['headers', 'queries']) {
      if (spec.replace?.[field]) spec.replace[field] = selectorsToArr(spec.replace[field], ': ')
      if (spec.patch?.[field]) spec.patch[field] = spec.patch[field].map((pair: string[]) => pair.join(': '))
    }
  }

  if (kind === 'IOChaos' && spec.attr) {
    spec.attr = selectorsToArr(spec.attr, ':')
  }

  if (kind === 'KernelChaos' && spec.failKernRequest) {
    spec.failKernRequest.callchain = (spec.failKernRequest.callchain ?? []).map((frame: Frame) => {
      if (!frame.parameters) {
        frame.parameters = ''
      }

      if (!frame.predicate) {
        frame.predicate = ''
      }

      return frame
    })
  }

  if (kind === 'StressChaos' && spec.stressors) {
    spec.stressors.cpu = {
      workers: '',
      load: '',
      options: [],
      ...spec.stressors.cpu,
    }

    spec.stressors.memory = {
      workers: '',
      options: [],
      ...spec.stressors.memory,
    }
  }

  if (kind === 'PhysicalMachineChaos') {
    const action: string = spec.action

    spec = {
      action,
      ...spec[action],
    }

    if (action.startsWith('disk')) {
      kind = 'DiskChaos' as any
    }

    if (action.startsWith('jvm')) {
      kind = 'JVMChaos'
    }

    if (action.startsWith('network')) {
      kind = 'NetworkChaos'
    }

    if (action.startsWith('process')) {
      kind = 'ProcessChaos' as any
    }

    if (action.startsWith('stress')) {
      kind = 'StressChaos'
    }

    if (action === 'clock') {
      kind = 'TimeChaos'
    }
  } else {
    const { selector, mode, value, duration, ...rest } = spec
    spec = rest
  }

  return {
    env,
    data: { kind, basic, spec },
  }
}

function validate(defaultI18n: string, i18n?: string) {
  return function (value: string) {
    let error

    if (value === '') {
      error = i18n ?? defaultI18n
    }

    return error
  }
}
export const validateName = (i18n?: string) => validate('The name is required', i18n)
export const validateDuration = (i18n?: string) => validate('The duration is required', i18n)
export const validateSchedule = (i18n?: string) => validate('The schedule is required', i18n)
export const validateDeadline = (i18n?: string) => validate('The deadline is required', i18n)
export const validateImage = (i18n?: string) => validate('The image is required', i18n)

export function constructWorkflow(basic: WorkflowBasic, templates: Template[]) {
  const { name, namespace, deadline } = basic
  const children: string[] = templates.map((d) => d.name)
  const realTemplates: Record<string, any>[] = []

  function pushTemplate(template: any) {
    if (!realTemplates.some((t) => t.name === template.name)) {
      realTemplates.push(template)
    }
  }

  function pushSingle(template: Template) {
    const exp = template.experiment
    const kind = exp.kind
    const { duration: deadline, ...rest } = exp.spec

    pushTemplate({
      name: template.name,
      templateType: kind,
      deadline,
      [templateTypeToFieldName(kind)]: rest,
    })
  }

  function recurInsertTemplates(templates: Template[]) {
    templates.forEach((t) => {
      switch (t.type) {
        case 'single':
          pushSingle(t)

          break
        case 'serial':
        case 'parallel':
        case 'custom':
          t.children!.forEach((d) => {
            if (d.children) {
              pushTemplate({
                name: d.name,
                templateType: _.upperFirst(d.type),
                deadline: d.deadline,
                children: d.children!.map((dd) => dd.name),
              })

              recurInsertTemplates(d.children)
            } else {
              if (d.type === 'suspend') {
                pushTemplate({
                  name: d.name,
                  templateType: 'Suspend',
                  deadline: d.deadline,
                })

                return
              }

              pushSingle(d)
            }
          })

          pushTemplate({
            name: t.name,
            templateType: _.upperFirst(t.type === 'custom' ? 'task' : t.type),
            deadline: t.type !== 'custom' ? t.deadline : undefined,
            children: t.type !== 'custom' ? t.children!.map((d) => d.name) : undefined,
            task:
              t.type === 'custom'
                ? {
                    container: t.custom?.container,
                  }
                : undefined,
            conditionalBranches: t.type === 'custom' ? t.custom?.conditionalBranches : undefined,
          })

          break
        case 'suspend':
          pushTemplate({
            name: t.name,
            templateType: 'Suspend',
            deadline: t.deadline,
          })

          break
        default:
          break
      }
    })
  }

  recurInsertTemplates(templates)

  return yaml.dump(
    {
      apiVersion: 'chaos-mesh.org/v1alpha1',
      kind: 'Workflow',
      metadata: {
        name,
        namespace,
      },
      spec: {
        entry: 'entry',
        templates: [
          {
            name: 'entry',
            templateType: 'Serial',
            deadline,
            children,
          },
          ...realTemplates,
        ],
      },
    },
    {
      replacer: (_, value) => {
        if (Array.isArray(value)) {
          return value.length ? value : undefined
        }

        switch (typeof value) {
          case 'string':
            return value !== '' ? value : undefined
          default:
            return value
        }
      },
    },
  )
}
