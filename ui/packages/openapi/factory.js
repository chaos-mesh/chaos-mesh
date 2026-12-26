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
import ts from 'typescript'

import {
  cleanMarkers,
  getUIFormDefault,
  getUIFormEnum,
  getUIFormRules,
  getUIFormWhen,
  isUIFormIgnore,
} from './utils.js'

const { factory } = ts

/**
 * Convert typescript internal type to form field type.
 *
 * @param {string} type
 * @return {string}
 */
export function typeTextToFieldType(type) {
  switch (type) {
    case 'string':
      return 'text'
    case 'number':
      return 'number'
    case 'boolean':
      return 'select'
    case 'string[]':
      return 'label'
    case 'number[]':
      return 'numbers'
    case '{[key: string]: string}':
    case '{ [key: string]: string }':
      return 'text-text'
    case 'string[][]':
    case '{[key: string]: string[]}':
    case '{ [key: string]: string[] }':
      return 'text-label'
    default:
      throw new Error(`Unsupported type: ${type}`)
  }
}

// A blank input is omitted on submit. Neither zero nor false means unset.
export function typeTextToInitialValue(type) {
  switch (typeTextToFieldType(type)) {
    case 'label':
    case 'numbers':
      return []
    case 'text-text':
    case 'text-label':
      return {}
    default:
      return ''
  }
}

function enumItems(comment, schema, label) {
  const annotated = getUIFormEnum(comment)
  if (!annotated.length) return schema.enum
  const items = schema.type === 'integer' || schema.type === 'number' ? annotated.map(Number) : annotated
  if (items.some((v) => Number.isNaN(v) || (schema.enum && !schema.enum.includes(v)))) {
    throw new Error(`Invalid enum for ${label}: ${items.join(', ')}`)
  }
  return items
}

function literalItems(type) {
  // TypeScript collapses a one-member union to a single literal.
  const variants = type.isUnion() ? type.types : [type]
  if (variants.every((v) => v.isStringLiteral() || v.isNumberLiteral())) {
    return variants.map((v) => v.value)
  }
}

// Resolve each property against its own parent, including repeated names
// such as port in different physical machine actions.
export function fieldData(node, parent, checker) {
  const label = node.name.text
  const comment = node.jsDoc?.[0]?.comment ?? ''
  const schema = parent.properties?.[label]
  if (!schema) throw new Error(`Missing CRD property for ${node.parent.name.text}.${label}`)

  const when = getUIFormWhen(comment)
  const rules = {
    ...getUIFormRules(comment, schema, label),
    ...(when && { when }),
    ...(parent.required?.includes(label) && { required: true }),
  }
  const multiple = ts.isArrayTypeNode(node.type)
  const element = multiple ? node.type.elementType : node.type
  const type = checker.getTypeAtLocation(element)
  const definition = ts.isTypeReferenceNode(element) && type.symbol?.declarations?.find(ts.isInterfaceDeclaration)
  if (definition) {
    const children = definition.members
      .filter((member) => !isUIFormIgnore(member.jsDoc?.[0]?.comment ?? ''))
      .map((member) => fieldData(member, multiple ? schema.items : schema, checker))
    return { field: 'ref', label, ...(multiple && { multiple }), children, ...rules }
  }

  // Orval represents []byte as number[], but the CRD expects base64 text.
  const bytes = schema.format === 'byte' && schema.type === 'string'
  const choices = enumItems(comment, schema.items ?? schema, label)
  const items = choices ?? literalItems(type)
  let typeText = (type.aliasSymbol?.declarations[0].type ?? node.type).getText()
  if (bytes) typeText = 'string'
  if (items) {
    const scalar = typeof items[0]
    typeText = multiple ? scalar + '[]' : scalar
  }

  const field = !multiple && items ? 'select' : typeTextToFieldType(typeText)
  // Keep lists such as IOChaos.methods open to values supplied by other
  // server versions when only the Dashboard client has a literal union.
  if (field === 'label' && items && !choices) rules.freeSolo = true
  const value = getUIFormDefault(comment, typeText, items) ?? typeTextToInitialValue(typeText)
  // Fail during generation if a CRD pattern cannot be used in the browser.
  if (schema.pattern) new RegExp(schema.pattern)
  for (const key of ['minimum', 'maximum', 'minLength', 'maxLength', 'pattern', 'format']) {
    if (schema[key] !== undefined) rules[key] = schema[key]
  }
  if (
    rules.minimum > rules.maximum ||
    (typeof value === 'number' && (value < rules.minimum || value > rules.maximum))
  ) {
    throw new Error(`Invalid range or initial value for ${label}`)
  }
  if (schema.default !== undefined) rules.serverDefault = schema.default

  return {
    field,
    label,
    value,
    items: typeText === 'boolean' ? [true, false] : items,
    helperText: cleanMarkers(comment),
    ...rules,
  }
}

function expression(value) {
  if (Array.isArray(value)) return factory.createArrayLiteralExpression(value.map(expression), !!value[0]?.field)
  if (typeof value === 'object') {
    return factory.createObjectLiteralExpression(
      Object.entries(value)
        .filter(([, v]) => v !== undefined)
        .map(([key, v]) => factory.createPropertyAssignment(key, expression(v))),
      true,
    )
  }
  if (typeof value === 'boolean') return value ? factory.createTrue() : factory.createFalse()
  if (typeof value === 'number') {
    return value < 0
      ? factory.createPrefixMinus(factory.createNumericLiteral(-value))
      : factory.createNumericLiteral(value)
  }
  return factory.createStringLiteral(value)
}

export function nodeToField(node, schema, checker) {
  return expression(fieldData(node, schema, checker))
}
