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
import { Stale } from '@/api/queryUtils'
import Checkbox from '@/mui-extends/Checkbox'
import Space from '@/mui-extends/Space'
import { useGetCommonChaosAvailableNamespaces } from '@/openapi'
import { useSettingStore } from '@/zustand/setting'
import AddIcon from '@mui/icons-material/Add'
import { Box, Button, Chip, Divider, FormHelperText, MenuItem, Typography } from '@mui/material'
import { eval as expEval, parse } from 'expression-eval'
import { Form, Formik, FormikProps, getIn } from 'formik'
import type { FormikConfig, FormikValues } from 'formik'
import _ from 'lodash'
import { Fragment, useEffect, useState } from 'react'

import { AutocompleteField, SelectField, Submit, TextField, TextTextField } from '@/components/FormField'
import { SpecialTemplateType } from '@/components/NewWorkflowNext/utils/convert'
import Scope from '@/components/Scope'
import Mode from '@/components/Scope/Mode'
import { T } from '@/components/T'

import { concatKindAction, isDeepEmpty, physicalMachineParams } from '@/lib/utils'

import Info from './Info'
import Schedule from './Schedule'
import {
  Belong,
  removeScheduleValues,
  scheduleInitialValues,
  scopeInitialValues,
  workflowNodeInfoInitialValues,
} from './data'
import { chooseSchemaByBelong, formFieldName, isInstant, validateFields } from './validation'

export interface AutoFormProps {
  belong?: Belong
  id?: uuid
  kind: string // e.g. 'PodChaos'
  act?: string // e.g. 'pod-failure'
  formikProps: Partial<Pick<FormikConfig<FormikValues>, 'initialValues' | 'onSubmit'>>
}

export interface AtomFormData {
  field: 'text' | 'number' | 'select' | 'label' | 'numbers' | 'text-text' | 'text-label' | 'ref'
  label: string
  value?: string | number | boolean | unknown[] | Record<string, unknown>
  required?: boolean
  minimum?: number
  maximum?: number
  minLength?: number
  maxLength?: number
  pattern?: string
  format?: string
  serverDefault?: string | number | boolean
  items?: any[]
  children?: AtomFormData[]
  multiple?: boolean
  multiline?: boolean
  freeSolo?: boolean
  helperText?: string
  when?: string
}

const AutoForm: ReactFCWithChildren<AutoFormProps> = ({
  belong = Belong.Experiment,
  id,
  kind,
  act: action,
  formikProps,
}) => {
  const kindAction = concatKindAction(kind, action)

  const useNewPhysicalMachine = useSettingStore((state) => state.useNewPhysicalMachine)
  const hasSelector =
    kind !== 'PhysicalMachineChaos' ||
    (formikProps.initialValues ? !!formikProps.initialValues.selector : useNewPhysicalMachine)
  const noScope =
    kind === SpecialTemplateType.Suspend || kind === SpecialTemplateType.Serial || kind === SpecialTemplateType.Parallel

  const [initialValues, setInitialValues] = useState<FormikValues>({
    id,
    kind,
    action,
    ...(kind === 'NetworkChaos' && { target: scopeInitialValues({ hasSelector: true }) }),
    ...(!noScope && scopeInitialValues({ hasSelector })),
    ...(belong === Belong.Workflow && { ...workflowNodeInfoInitialValues, templateType: kind }),
  })
  const [form, setForm] = useState<AtomFormData[]>([])

  const { data: namespaces } = useGetCommonChaosAvailableNamespaces({
    query: {
      enabled: false,
      staleTime: Stale.DAY,
    },
  })

  useEffect(() => {
    function formToRecords(form: AtomFormData[]) {
      return form.reduce((acc, d) => {
        if (d.field === 'ref') {
          acc[d.label] = d.multiple ? [formToRecords(d.children!)] : formToRecords(d.children!)
        } else {
          acc[formFieldName(kind, d.label)] = d.value
        }

        return acc
      }, {} as FormikValues)
    }

    function normalizeSelectValues(fields: AtomFormData[], values: FormikValues, nested = false): FormikValues {
      let next = values
      for (const field of fields) {
        const key = nested ? field.label : formFieldName(kind, field.label)
        const raw = next[key]
        if (field.field === 'ref' && raw) {
          const normalized =
            field.multiple && Array.isArray(raw)
              ? raw.map((item) => (_.isPlainObject(item) ? normalizeSelectValues(field.children!, item, true) : item))
              : _.isPlainObject(raw)
                ? normalizeSelectValues(field.children!, raw, true)
                : raw
          if (normalized !== raw) next = { ...next, [key]: normalized }
        } else if (field.field === 'select' && typeof field.items?.[0] === 'string' && typeof raw === 'string') {
          const trimmed = raw.trim()
          if (trimmed !== raw && (trimmed === '' || field.items.includes(trimmed))) {
            next = { ...next, [key]: trimmed }
          }
        }
      }
      return next
    }

    async function loadData() {
      if (
        kind === SpecialTemplateType.Suspend ||
        kind === SpecialTemplateType.Serial ||
        kind === SpecialTemplateType.Parallel
      ) {
        setInitialValues((oldValues) => _.merge({}, oldValues, formikProps.initialValues))

        return
      }

      const { data }: { data: AtomFormData[] } = await import(`../../formik/${kind}.ts`)
      const form = action
        ? data.flatMap((d) => {
            // Since some selectors are not yet supported, ignore target for now.
            if (kind === 'NetworkChaos' && d.label === 'target') {
              return []
            }

            if (kind === 'PhysicalMachineChaos' && hasSelector && d.label === 'address') {
              return []
            }

            if (d.when) {
              const parsed = parse(d.when)

              if (!expEval(parsed, { action })) {
                // JVMChaos controller applies existing ruleData for every action.
                // Keep a non-empty ruleData visible on edit so it can be updated or cleared.
                if (
                  kind === 'JVMChaos' &&
                  d.label === 'ruleData' &&
                  !isDeepEmpty(formikProps.initialValues?.ruleData)
                ) {
                  return [{ ...d, required: false }]
                }

                return []
              }
            }

            return [d]
          })
        : data

      const loaded = formikProps.initialValues
        ? normalizeSelectValues(form, formikProps.initialValues)
        : formToRecords(form)
      setInitialValues((oldValues) => _.merge({}, oldValues, loaded))
      setForm(form)
    }

    if (kind) {
      loadData()
    }
  }, [kind, action, hasSelector, formikProps.initialValues])

  const renderForm = (
    form: AtomFormData[],
    props: FormikProps<FormikValues>,
    parent?: string,
    index?: number,
  ): React.ReactNode[] => {
    const { values, errors, touched, setFieldValue, submitCount } = props

    return form.map(({ field, label, items, helperText, children, multiple, multiline, serverDefault, freeSolo }) => {
      const prefix = index === undefined ? parent : `${parent}[${index}]`
      const _label = prefix ? `${prefix}.${label}` : formFieldName(kind, label)
      const error = (submitCount || getIn(touched, _label)) && getIn(errors, _label)
      const value = getIn(values, _label)
      const fieldProps = {
        name: _label,
        label,
        error: !!error,
        helperText: error || helperText,
      }

      switch (field) {
        case 'text':
        case 'number':
          return (
            <TextField
              key={_label}
              {...fieldProps}
              type={field}
              {...(multiline && { multiline, minRows: 3, maxRows: 12 })}
              value={value ?? ''}
              placeholder={serverDefault !== undefined ? `Default (${serverDefault})` : undefined}
            />
          )
        case 'select': {
          const fallback =
            serverDefault ?? (kind === 'PhysicalMachineChaos' && label === 'flushConfig' ? true : undefined)
          return (
            <SelectField key={_label} {...fieldProps} value={value ?? ''} displayEmpty>
              <MenuItem value="">{fallback === undefined ? 'Unset' : `Default (${fallback})`}</MenuItem>
              {items!.map((option) => (
                <MenuItem key={option.toString()} value={option}>
                  {option.toString()}
                </MenuItem>
              ))}
            </SelectField>
          )
        }
        case 'label':
          return (
            <AutocompleteField
              key={_label}
              {...fieldProps}
              freeSolo={freeSolo ?? !items}
              multiple
              options={items ?? []}
            />
          )
        case 'numbers':
          return (
            <TextField
              key={_label}
              {...fieldProps}
              placeholder="Comma-separated numbers"
              value={Array.isArray(value) ? value.join(',') : (value ?? '')}
              onChange={(event) => {
                const input = event.target.value
                const numbers = input
                  .split(',')
                  .map((v) => (v.trim() && Number.isSafeInteger(Number(v)) ? Number(v) : v))
                setFieldValue(_label, input ? numbers : [])
              }}
            />
          )
        case 'text-text':
        case 'text-label':
          return (
            <TextTextField
              key={_label}
              name={_label}
              label={label}
              helperText={fieldProps.helperText}
              valueLabeled={field === 'text-label'}
            />
          )
        case 'ref': {
          const isMultiple = multiple && _.isArray(value)

          return (
            <Box key={_label}>
              <Typography fontWeight={500} mb={3}>
                {label}
              </Typography>
              {helperText && <FormHelperText>{helperText}</FormHelperText>}
              <Space direction="row">
                <Divider orientation="vertical" flexItem />
                <Space>
                  {isMultiple
                    ? value.map((_, index) => (
                        <Fragment key={index}>
                          <Box>
                            <Chip
                              label={`Item ${index + 1}`}
                              color="primary"
                              size="small"
                              onDelete={() => {
                                setFieldValue(
                                  _label,
                                  value.filter((_, i) => i !== index),
                                )
                              }}
                            />
                          </Box>
                          {renderForm(children!, props, _label, index)}
                        </Fragment>
                      ))
                    : renderForm(children!, props, _label)}
                  {isMultiple && (
                    <Box>
                      <Button
                        variant="contained"
                        startIcon={<AddIcon />}
                        onClick={() => {
                          setFieldValue(_label, [...value, _.mapValues(value[0], () => '')])
                        }}
                      >{`Add ${label} Item`}</Button>
                    </Box>
                  )}
                </Space>
              </Space>
            </Box>
          )
        }
      }
    })
  }

  return (
    <Formik
      enableReinitialize
      initialValues={initialValues}
      validationSchema={chooseSchemaByBelong(belong, kind, action)}
      validate={(values) =>
        validateFields(form, values, kind, kind === 'PhysicalMachineChaos' ? formikProps.initialValues : undefined)
      }
      onSubmit={(values, helpers) => {
        if (kind === 'PhysicalMachineChaos' && action) {
          values = { ...values, [action]: physicalMachineParams(values[action], formikProps.initialValues?.[action]) }
        }
        return formikProps.onSubmit!(values, helpers)
      }}
    >
      {(props) => (
        <Form>
          <Space>
            <Typography variant="h6" fontWeight="bold">
              {kindAction}
            </Typography>
            {action && (
              <SelectField
                name="action"
                label="action"
                helperText="The action of the experiment. Automatic filling."
                disabled
              >
                <MenuItem value={action}>{action}</MenuItem>
              </SelectField>
            )}
            {renderForm(form, props)}
            {kind === 'NetworkChaos' && (
              <>
                <Typography fontWeight={500} mb={3}>
                  target
                </Typography>
                <Space direction="row">
                  <Divider orientation="vertical" flexItem />
                  <Scope
                    env="k8s"
                    kind={kind}
                    namespaces={namespaces!}
                    scope="target.selector"
                    modeScope="target"
                    previewTitle={<T id="newE.target.network.target.podsPreview" />}
                  />
                </Space>
              </>
            )}
            {kind !== SpecialTemplateType.Suspend &&
              kind !== SpecialTemplateType.Serial &&
              kind !== SpecialTemplateType.Parallel && (
                <>
                  <Divider />
                  <Typography variant="h6">
                    <T id="newE.steps.scope" />
                  </Typography>
                  {hasSelector ? (
                    <Scope
                      env={kind === 'PhysicalMachineChaos' ? 'physic' : 'k8s'}
                      kind={kind}
                      namespaces={namespaces!}
                    />
                  ) : (
                    <Mode modeScope="" />
                  )}
                  <Divider />
                  <Box>
                    <Typography variant="h6">Schedule</Typography>
                    <Checkbox
                      label="Scheduled"
                      helperText={`Check the box to convert ${kindAction} into a Schedule.`}
                      checked={!!props.values.scheduled}
                      onChange={(_, checked) => {
                        props.setValues(
                          checked
                            ? { ...props.values, ...scheduleInitialValues, scheduled: true }
                            : {
                                ...removeScheduleValues(props.values),
                                ...(isInstant(kind, action) && { deadline: '' }),
                              },
                        )
                      }}
                    />
                  </Box>
                  {props.values.scheduled && <Schedule />}
                  <Divider />
                </>
              )}
            <Typography variant="h6">Info</Typography>
            <Info belong={belong} kind={kind} action={action} />
            <Submit />
          </Space>
        </Form>
      )}
    </Formik>
  )
}

export default AutoForm
