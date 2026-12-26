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
import { type FormikValues, getIn, setIn } from 'formik'
import { array, object, string } from 'yup'

import { schema as scheduleSchema } from '@/components/Schedule/types'

import { isDeepEmpty } from '@/lib/utils'

import { Belong } from './data'
import type { AtomFormData } from './index'

// Both the workflow template and the Byteman rule use "name" in YAML.
export function formFieldName(kind: string, label: string) {
  return kind === 'JVMChaos' && label === 'name' ? 'ruleName' : label
}

// The physical machine webhook trims enum values before validating them.
// Keep the original YAML value until the user changes the selection.
export function selectValue(kind: string, items: unknown[] | undefined, value: unknown) {
  return kind === 'PhysicalMachineChaos' && typeof items?.[0] === 'string' && typeof value === 'string'
    ? value.trim()
    : value
}

function fieldError(field: AtomFormData, value: unknown, explicitEmpty: boolean) {
  const options = field.items
  if (isDeepEmpty(value)) {
    if (field.required) return 'This field is required.'
    // Optional physical machine string enums accept an explicit empty string.
    // Other fields still need their type and length checks on YAML import.
    if (!explicitEmpty || (field.field === 'select' && typeof options?.[0] === 'string')) return
  }

  if (options && !field.freeSolo && (Array.isArray(value) ? value : [value]).some((v) => !options.includes(v))) {
    return 'Select a listed value.'
  }
  if (field.field === 'numbers' && (!Array.isArray(value) || !value.every(Number.isSafeInteger))) {
    return 'Enter whole numbers separated by commas.'
  }
  if (field.field === 'number') {
    if (typeof value !== 'number' || !Number.isSafeInteger(value)) return 'Enter a safe integer.'
    if (field.minimum !== undefined && value < field.minimum) return `Enter at least ${field.minimum}.`
    if (field.maximum !== undefined && value > field.maximum) return `Enter at most ${field.maximum}.`
  }

  if (typeof value !== 'string') return
  if (field.minLength !== undefined && [...value].length < field.minLength)
    return `Enter at least ${field.minLength} characters.`
  if (field.maxLength !== undefined && [...value].length > field.maxLength)
    return `Enter at most ${field.maxLength} characters.`
  if (field.pattern && !new RegExp(field.pattern).test(value)) return `Expected format: ${field.pattern}`
  if (field.format === 'byte' && !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(value)) {
    return 'Enter a base64-encoded string.'
  }
}

export function validateFields(form: AtomFormData[], values: FormikValues, kind: string, original?: FormikValues) {
  let errors = {}
  function visit(fields: AtomFormData[], parent = '') {
    for (const field of fields) {
      const path = parent ? `${parent}.${field.label}` : formFieldName(kind, field.label)
      const raw = getIn(values, path)
      const value = field.field === 'select' ? selectValue(kind, field.items, raw) : raw
      if (field.field === 'ref') {
        // A selected action has an active parameter group. Other optional
        // objects (such as HTTP TLS) only exist once a value is supplied.
        if (!field.required && path !== values.action && isDeepEmpty(value)) continue
        if (field.multiple && Array.isArray(value)) {
          value.forEach((_, i) => visit(field.children!, `${path}[${i}]`))
        } else {
          visit(field.children!, path)
        }
        continue
      }

      // physicalMachineParams preserves empty strings from imported YAML.
      const explicitEmpty = kind === 'PhysicalMachineChaos' && value === '' && getIn(original, path) === ''
      const message = fieldError(field, value, explicitEmpty)
      if (message) errors = setIn(errors, path, message)
    }
  }
  visit(form)
  return errors
}

const scopeInitialValuesSchema = {
  selector: object({
    namespaces: array().min(1),
  }),
}

export function isInstant(kind: string, action?: string) {
  if (kind === 'PodChaos' && (action === 'pod-kill' || action === 'container-kill')) {
    return true
  }

  return false
}

const workflowNodeInfoSchema = (kind: string, action?: string) => ({
  name: string().trim().required(),
  deadline: string()
    .trim()
    .when('scheduled', {
      is: (scheduled: boolean) => scheduled || !isInstant(kind, action),
      then: string().required(),
    }),
  startingDeadlineSeconds: scheduleSchema.startingDeadlineSeconds,
})

const workflowSchema = (kind: string, action?: string) => {
  return kind !== 'Suspend'
    ? object({
        ...(kind !== 'PhysicalMachineChaos' && scopeInitialValuesSchema),
        ...workflowNodeInfoSchema(kind, action),
      })
    : null
}

export function chooseSchemaByBelong(belong: Belong, kind: string, action?: string) {
  switch (belong) {
    case Belong.Workflow:
      return workflowSchema(kind, action)
  }
}
