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

/**
 * @callback filterCallbackFn
 * @param {ts.Node} node
 * @return {boolean}
 */

/**
 * Visit all children in given node and filter them.
 *
 * @export
 * @param {ts.Node} node
 * @param {ts.Node[]} nodes
 * @param {filterCallbackFn} filterCallbackFn
 */
export function visitFilter(node, nodes, filterCallbackFn) {
  node.forEachChild((n) => {
    filterCallbackFn(n) && nodes.push(n)

    visitFilter(n, nodes, filterCallbackFn)
  })

  return nodes
}

const UI_FORM_ENUM = /\+ui:form:enum=([^\s]+)/
const KUBEBUILDER_VALIDATION_ENUM = /\+kubebuilder:validation:Enum=([^\s]+)/
const UI_FORM_DEFAULT = /\+ui:form:default=([^\s]*)/
const UI_FORM_REQUIRED = /\+ui:form:required(?=\s|$)/
const UI_FORM_MULTILINE = /\+ui:form:multiline(?=\s|$)/
const UI_FORM_LIMIT = /\+ui:form:(minimum|maximum)=([^\s]*)/g
const UI_FORM_WHEN = /\+ui:form:when=([^\n]+?)(?=\s+\+|\n|$)/

export function getUIFormEnum(s) {
  const matched = s.match(UI_FORM_ENUM) || s.match(KUBEBUILDER_VALIDATION_ENUM)
  return matched ? matched[1].split(';') : []
}

// Go markers are strings, even for boolean and numeric controls. Only
// coerce according to the field type so values like "5" stay strings.
export function getUIFormDefault(comment, type, items) {
  const raw = comment.match(UI_FORM_DEFAULT)?.[1]
  if (raw === undefined) return undefined

  let value = raw
  if (type === 'boolean' && ['true', 'false'].includes(raw)) value = raw === 'true'
  if (type === 'number' && raw && Number.isFinite(Number(raw))) value = Number(raw)
  if (!raw || typeof value !== type || (items && !items.includes(value))) {
    throw new Error('Invalid +ui:form:default=' + raw + ' for ' + type)
  }
  return value
}

// Extra constraints apply only to the active action in the Dashboard.
// They must not override constraints already defined by the CRD.
export function getUIFormRules(comment, schema, label) {
  const rules = UI_FORM_REQUIRED.test(comment) ? { required: true } : {}
  if (UI_FORM_MULTILINE.test(comment)) {
    if (schema.type !== 'string' || schema.format === 'byte' || schema.enum || getUIFormEnum(comment).length) {
      throw new Error(`Expected a text field for +ui:form:multiline on ${label}`)
    }
    rules.multiline = true
  }
  for (const [, key, raw] of comment.matchAll(UI_FORM_LIMIT)) {
    const limit = Number(raw)
    if (
      schema.type !== 'integer' ||
      !raw ||
      !Number.isSafeInteger(limit) ||
      (schema[key] !== undefined && schema[key] !== limit)
    ) {
      throw new Error(`Invalid ${key} for ${label}: ${raw}`)
    }
    rules[key] = limit
  }
  return rules
}

export function getUIFormWhen(s) {
  return s.match(UI_FORM_WHEN)?.[1].trim() || false
}

export function isUIFormIgnore(s) {
  return /\+ui:form:ignore(?:\s|$)/.test(s)
}

export function cleanMarkers(s) {
  // Kubebuilder rules, including quoted CEL expressions, can contain spaces.
  const text = s
    .replace(/\+kubebuilder:[^\n]*/g, '')
    .replace(UI_FORM_WHEN, '')
    .replace(UI_FORM_ENUM, '')
    .replace(UI_FORM_DEFAULT, '')
    .replace(UI_FORM_REQUIRED, '')
    .replace(UI_FORM_MULTILINE, '')
    .replace(UI_FORM_LIMIT, '')
    .replace(/\+optional/g, '')
    .replace(/\n/g, ' ')
    .trim()

  return (s.includes('+optional') && !UI_FORM_REQUIRED.test(s) ? 'Optional. ' + text : text).trim()
}
