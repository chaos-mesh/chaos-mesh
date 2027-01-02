/*
 * Copyright 2022 Chaos Mesh Authors.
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
import Space from '@/mui-extends/Space'
import {
  getGetCommonAnnotationsQueryOptions,
  getGetCommonLabelsQueryOptions,
  getGetCommonPhysicalmachineAnnotationsQueryOptions,
  getGetCommonPhysicalmachineLabelsQueryOptions,
  usePostCommonPhysicalmachines,
  usePostCommonPods,
} from '@/openapi'
import type { V1LabelSelectorRequirement } from '@/openapi/index.schemas'
import type { Env } from '@/zustand/experiment'
import { useSettingStore } from '@/zustand/setting'
import { MenuItem, Typography } from '@mui/material'
import { useQuery } from '@tanstack/react-query'
import { getIn, useFormikContext } from 'formik'
import { useEffect, useMemo } from 'react'

import { podPhases } from '@/components/AutoForm/data'
import { AutocompleteField, SelectField } from '@/components/FormField'
import MoreOptions from '@/components/MoreOptions'
import { T } from '@/components/T'

import { arrToObjBySep, objToArrBySep } from '@/lib/utils'

import Mode from './Mode'
import TargetsTable from './TargetsTable'

interface ScopeProps {
  env: Env
  namespaces: string[]
  scope?: string
  modeScope?: string
  previewTitle?: string | JSX.Element
}

const emptySelectors: string[] = []
const emptySelectorMap: Record<string, string> = {}
const emptyExpressionSelectors: V1LabelSelectorRequirement[] = []

const Scope = ({ env, namespaces, scope = 'selector', modeScope = '', previewTitle }: ScopeProps) => {
  const { initialValues, values, setFieldValue, errors, touched } = useFormikContext()
  const {
    namespaces: currentNamespaces = emptySelectors,
    fieldSelectors: currentFields = emptySelectorMap,
    labelSelectors: currentLabels = emptySelectors,
    expressionSelectors: currentExpressions = emptyExpressionSelectors,
    annotationSelectors: currentAnnotations = emptySelectors,
    nodes: currentNodes = emptySelectors,
    nodeSelectors: currentNodeSelectors = emptySelectorMap,
    podPhaseSelectors: currentPodPhases = emptySelectors,
  } = getIn(values, scope) || {}

  const enableKubeSystemNS = useSettingStore((state) => state.enableKubeSystemNS)

  const namespaceList = currentNamespaces.join(',')
  const options = { query: { enabled: currentNamespaces.length > 0, initialData: {} } }
  const { data: labels } = useQuery(
    env === 'k8s'
      ? getGetCommonLabelsQueryOptions({ podNamespaceList: namespaceList }, options)
      : getGetCommonPhysicalmachineLabelsQueryOptions({ physicalMachineNamespaceList: namespaceList }, options),
  )
  const { data: annotations } = useQuery(
    env === 'k8s'
      ? getGetCommonAnnotationsQueryOptions({ podNamespaceList: namespaceList }, options)
      : getGetCommonPhysicalmachineAnnotationsQueryOptions({ physicalMachineNamespaceList: namespaceList }, options),
  )
  const kvSeparator = ': '
  const labelKVs = useMemo(() => objToArrBySep(labels!, kvSeparator), [labels])
  const annotationKVs = useMemo(() => objToArrBySep(annotations!, kvSeparator), [annotations])

  const { data: pods, mutate: postPods } = usePostCommonPods()
  const { data: physicalMachines, mutate: postPhysicalMachines } = usePostCommonPhysicalmachines()

  const targets = env === 'k8s' ? pods : physicalMachines

  useEffect(() => {
    // Set namespaces automatically when `targetNamespace` is set because there is only one namespace.
    if (namespaces.length === 1) {
      if (!getIn(initialValues, `${scope}.namespaces`)?.length) {
        setFieldValue(`${scope}.namespaces`, namespaces)
      }
      if (scope === 'spec.selector' && !getIn(initialValues, 'metadata.namespace')) {
        setFieldValue('metadata.namespace', namespaces[0])
      }
    }
  }, [initialValues, namespaces, scope, setFieldValue])

  useEffect(() => {
    if (currentNamespaces.length > 0) {
      // Get different targets according to the env.
      if (env === 'k8s') {
        postPods({
          data: {
            namespaces: currentNamespaces,
            fieldSelectors: currentFields,
            labelSelectors: arrToObjBySep(currentLabels, kvSeparator),
            expressionSelectors: currentExpressions,
            annotationSelectors: arrToObjBySep(currentAnnotations, kvSeparator),
            nodes: currentNodes,
            nodeSelectors: currentNodeSelectors,
            podPhaseSelectors: currentPodPhases,
          },
        })
      } else {
        postPhysicalMachines({
          data: {
            namespaces: currentNamespaces,
            labelSelectors: arrToObjBySep(currentLabels, kvSeparator),
            annotationSelectors: arrToObjBySep(currentAnnotations, kvSeparator),
          },
        })
      }
    }
  }, [
    currentNamespaces,
    currentFields,
    currentLabels,
    currentExpressions,
    currentAnnotations,
    currentNodes,
    currentNodeSelectors,
    currentPodPhases,
    env,
    postPods,
    postPhysicalMachines,
  ])

  return (
    <Space>
      <AutocompleteField
        freeSolo
        multiple
        name={`${scope}.namespaces`}
        label={<T id="k8s.namespaceSelectors" />}
        helperText={
          getIn(touched, `${scope}.namespaces`) && getIn(errors, `${scope}.namespaces`) ? (
            getIn(errors, `${scope}.namespaces`)
          ) : (
            <T id="newE.scope.namespaceSelectorsHelper" />
          )
        }
        options={enableKubeSystemNS ? namespaces : namespaces.filter((d) => d !== 'kube-system')}
        error={getIn(errors, `${scope}.namespaces`) && getIn(touched, `${scope}.namespaces`) ? true : false}
      />

      <AutocompleteField
        freeSolo
        multiple
        name={`${scope}.labelSelectors`}
        label={<T id="k8s.labelSelectors" />}
        helperText={<T id="newE.scope.labelSelectorsHelper" />}
        options={labelKVs}
      />

      <MoreOptions>
        <AutocompleteField
          freeSolo
          multiple
          name={`${scope}.annotationSelectors`}
          label={<T id="k8s.annotationSelectors" />}
          helperText={<T id="newE.scope.annotationSelectorsHelper" />}
          options={annotationKVs}
        />

        {env === 'k8s' && (
          <SelectField<string[]>
            multiple
            name={`${scope}.podPhaseSelectors`}
            label={<T id="k8s.podPhaseSelectors" />}
            helperText={<T id="newE.scope.phaseSelectorsHelper" />}
            fullWidth
          >
            {podPhases.map((option) => (
              <MenuItem key={option} value={option}>
                {option}
              </MenuItem>
            ))}
          </SelectField>
        )}
      </MoreOptions>

      <Mode modeScope={modeScope} />

      <div>
        <Typography fontWeight="medium">
          {previewTitle || <T id={`newE.scope.target${env === 'k8s' ? 'Pods' : 'PhysicalMachines'}Preview`} />}
        </Typography>
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          <T id={`newE.scope.target${env === 'k8s' ? 'Pods' : 'PhysicalMachines'}PreviewHelper`} />
        </Typography>
      </div>

      {targets ? (
        <TargetsTable env={env} scope={scope} modeScope={modeScope} data={targets} />
      ) : (
        <Typography variant="body2" fontWeight="medium">
          <T id={`newE.scope.no${env === 'k8s' ? 'Pods' : 'PhysicalMachines'}Found`} />
        </Typography>
      )}
    </Space>
  )
}

interface ConditionalScopeProps extends ScopeProps {
  kind: string
}

const ConditionalScope = ({ kind, ...rest }: ConditionalScopeProps) => {
  const disabled = kind === 'AWSChaos' || kind === 'GCPChaos'

  if (disabled) {
    return (
      <Typography
        variant="body2"
        sx={{ color: 'text.disabled' }}
      >{`${kind} does not need to define the scope.`}</Typography>
    )
  }

  return <Scope {...rest} />
}

export default ConditionalScope
