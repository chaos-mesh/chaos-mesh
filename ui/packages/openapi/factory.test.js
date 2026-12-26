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

import { fieldData, typeTextToFieldType, typeTextToInitialValue } from './factory.js'
import { specSchema } from './index.js'

describe('openapi => factory', () => {
  test('typeTextToFieldType', () => {
    expect(typeTextToFieldType('string')).toBe('text')
    expect(typeTextToFieldType('string[]')).toBe('label')
    expect(typeTextToFieldType('number[]')).toBe('numbers')
    expect(typeTextToFieldType('{ [key: string]: string }')).toBe('text-text')
    expect(typeTextToFieldType('string[][]')).toBe('text-label')
    expect(typeTextToFieldType('{ [key: string]: string[] }')).toBe('text-label')
    expect(typeTextToFieldType('number')).toBe('number')
    expect(typeTextToFieldType('boolean')).toBe('select')
    expect(() => typeTextToFieldType('unknown')).toThrowError()
  })

  test('typeTextToInitialValue', () => {
    expect(typeTextToInitialValue('string')).toBe('')
    expect(typeTextToInitialValue('string[]')).toEqual([])
    expect(typeTextToInitialValue('number[]')).toEqual([])
    expect(typeTextToInitialValue('string[][]')).toEqual({})
    expect(typeTextToInitialValue('{ [key: string]: string }')).toEqual({})
    expect(typeTextToInitialValue('{ [key: string]: string[] }')).toEqual({})
    expect(typeTextToInitialValue('number')).toBe('')
    expect(typeTextToInitialValue('boolean')).toBe('')
    expect(() => typeTextToInitialValue('other')).toThrowError()
  })
})

describe('generated form fields', () => {
  const source = '../../app/src/openapi/index.schemas.ts'
  const program = ts.createProgram([source], { types: [] })
  const checker = program.getTypeChecker()
  const interfaces = program.getSourceFile(source).statements.filter(ts.isInterfaceDeclaration)

  function field(kind, name) {
    const spec = interfaces.find((node) => node.name.text === `V1alpha1${kind}Spec`)
    const member = spec.members.find((node) => node.name.text === name)
    return fieldData(member, specSchema(kind), checker)
  }

  test('keeps server defaults separate from the initial value, even for zero', () => {
    expect(field('NetworkChaos', 'direction')).toMatchObject({
      field: 'select',
      items: ['to', 'from', 'both'],
      value: '',
      serverDefault: 'to',
    })
    expect(field('IOChaos', 'percent')).toMatchObject({ value: '', serverDefault: 100 })
    const stressors = field('StressChaos', 'stressors')
    const memory = stressors.children.find(({ label }) => label === 'memory')
    expect(memory.required).toBeUndefined()
    expect(memory.children).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ label: 'workers', required: true, maximum: 8192 }),
        expect.objectContaining({ label: 'oomScoreAdj', minimum: -1000, maximum: 1000, value: '', serverDefault: 0 }),
      ]),
    )
  })

  test('reads required and single-choice fields from a nested CRD schema', () => {
    const patch = field('HTTPChaos', 'patch')
    const body = patch.children.find(({ label }) => label === 'body')
    expect(body.required).toBeUndefined()
    expect(body.children).toMatchObject([
      { label: 'type', field: 'select', items: ['JSON'], value: '', required: true },
      { label: 'value', required: true },
    ])
    expect(field('HTTPChaos', 'replace').children).toContainEqual(
      expect.objectContaining({ label: 'body', field: 'text', format: 'byte' }),
    )
  })

  test('retains array enums and the original regular expression', () => {
    expect(field('IOChaos', 'methods')).toMatchObject({
      field: 'label',
      items: expect.arrayContaining(['read', 'write']),
      freeSolo: true,
      value: [],
    })
    const delay = field('NetworkChaos', 'delay')
    expect(delay.when).toBe("action=='delay'")
    const latency = delay.children.find(({ label }) => label === 'latency')
    expect(latency.required).toBe(true)
    expect('1.5ms').toMatch(new RegExp(latency.pattern))
    expect('1x5ms').not.toMatch(new RegExp(latency.pattern))
    expect(field('IOChaos', 'volumePath')).toMatchObject({ required: true, minLength: 1 })
  })

  test('resolves each physical machine action against its own parameter schema', () => {
    const action = field('PhysicalMachineChaos', 'http-delay')
    expect(action.when).toBe("action=='http-delay'")
    expect(action.children).toContainEqual(expect.objectContaining({ label: 'port', minimum: 1, maximum: 65535 }))
    expect(action.children).toContainEqual(
      expect.objectContaining({ label: 'proxy_ports', field: 'numbers', required: true }),
    )
    expect(field('PhysicalMachineChaos', 'disk-fill').children).toContainEqual(
      expect.objectContaining({ label: 'path', minLength: 1 }),
    )
  })

  test('uses UI markers for plain fields and preserves typed defaults', () => {
    const file = ts.createSourceFile(
      'fields.ts',
      `
      interface Fields {
        /** Direction
         * +ui:form:enum=to;from;both
         * +ui:form:default=to
         */
        direction?: string
        /** +ui:form:default=false */
        enabled?: boolean
        /** +ui:form:default=0 */
        count?: number
        /** +ui:form:default=5 */
        version?: string
        mode?: 'only'
      }`,
      ts.ScriptTarget.Latest,
      true,
    )
    const fields = file.statements[0].members
    const parent = { properties: { direction: {}, enabled: { default: true }, count: {}, version: {}, mode: {} } }
    expect(fields.map((node) => fieldData(node, parent, checker))).toMatchObject([
      { field: 'select', items: ['to', 'from', 'both'], value: 'to', helperText: 'Direction' },
      { value: false, serverDefault: true, items: [true, false] },
      { value: 0 },
      { value: '5' },
      { field: 'select', value: '', items: ['only'] },
    ])
    const conflicting = { properties: { direction: { enum: ['to'] } } }
    expect(() => fieldData(fields[0], conflicting, checker)).toThrow('Invalid enum for direction')
  })
})
