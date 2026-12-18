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
import { Stale } from '@/api/queryUtils'
import Paper from '@/mui-extends/Paper'
import SkeletonN from '@/mui-extends/SkeletonN'
import Space from '@/mui-extends/Space'
import { useGetCommonChaosAvailableNamespaces } from '@/openapi'
import { useExperimentActions, useExperimentStore } from '@/zustand/experiment'
import { useSettingStore } from '@/zustand/setting'
import CheckIcon from '@mui/icons-material/Check'
import PublishIcon from '@mui/icons-material/Publish'
import UndoIcon from '@mui/icons-material/Undo'
import { Box, Button, Divider, Grid, MenuItem, Typography } from '@mui/material'
import { Form, Formik } from 'formik'
import _ from 'lodash'
import { useEffect, useMemo, useState } from 'react'

import { LabelField, SelectField, TextField } from '@/components/FormField'
import MoreOptions from '@/components/MoreOptions'
import { Fields as ScheduleSpecificFields, data as scheduleSpecificData } from '@/components/Schedule/types'
import Scope from '@/components/Scope'
import DeprecatedAddress from '@/components/Scope/DeprecatedAddress'
import i18n from '@/components/T'

import { isDeepEmpty } from '@/lib/utils'

import basicData, { schema as basicSchema } from './data/basic'
import Scheduler from './form/Scheduler'

interface Step2Props {
  inWorkflow?: boolean
  inSchedule?: boolean
}

const Step2: ReactFCWithChildren<Step2Props> = ({ inWorkflow = false, inSchedule = false }) => {
  const {
    step2,
    env,
    fromExternal,
    kindAction: [kind],
    basic,
  } = useExperimentStore()
  const { setBasic, setStep2 } = useExperimentActions()
  const useNewPhysicalMachine = useSettingStore((state) => state.useNewPhysicalMachine)
  // Keep the targeting method of an imported experiment even if the local preference differs.
  const useAddress =
    env === 'physic' &&
    (fromExternal
      ? !!basic.spec.address?.length || (isDeepEmpty(basic.spec.selector) && !useNewPhysicalMachine)
      : !useNewPhysicalMachine)
  const scopeDisabled = kind === 'AWSChaos' || kind === 'GCPChaos'
  const schema = basicSchema({ env, scopeDisabled, scheduled: inSchedule, needDeadline: inWorkflow })
  const originalInit = useMemo(
    () =>
      inSchedule
        ? {
            metadata: basicData.metadata,
            spec: {
              ...basicData.spec,
              ...scheduleSpecificData,
            },
          }
        : basicData,
    [inSchedule],
  )
  const [init, setInit] = useState(originalInit)

  const { data: namespaces } = useGetCommonChaosAvailableNamespaces({
    query: {
      enabled: false,
      staleTime: Stale.DAY,
    },
  })

  useEffect(() => {
    if (!_.isEmpty(basic)) {
      setInit({
        metadata: {
          ...originalInit.metadata,
          ...basic.metadata,
        },
        spec: {
          ...originalInit.spec,
          ...basic.spec,
          selector: {
            ...originalInit.spec.selector,
            ...basic.spec.selector,
          },
        },
      })
    }
  }, [originalInit, basic])

  const handleOnSubmitStep2 = (_values: Record<string, any>) => {
    const values = schema.cast(_values) as Record<string, any>

    if (import.meta.env.DEV) {
      console.info('Debug handleSubmitStep2:', values)
    }

    setBasic({ ...values, spec: _.omit(values.spec, useAddress ? 'selector' : 'address') })
    setStep2(true)
  }

  const handleUndo = () => setStep2(false)

  return (
    <Paper sx={{ borderColor: step2 ? 'success.main' : undefined }}>
      <Box display="flex" justifyContent="space-between" mb={step2 ? 0 : 6}>
        <Box display="flex" alignItems="center">
          {step2 && (
            <Box display="flex" mr={3}>
              <CheckIcon sx={{ color: 'success.main' }} />
            </Box>
          )}
          <Typography>{i18n(`${inSchedule ? 'newS' : 'newE'}.titleStep2`)}</Typography>
        </Box>
        {step2 && <UndoIcon onClick={handleUndo} sx={{ cursor: 'pointer' }} />}
      </Box>
      <Box position="relative" hidden={step2}>
        <Formik
          enableReinitialize
          initialValues={init}
          validationSchema={schema}
          validateOnChange={false}
          onSubmit={handleOnSubmitStep2}
        >
          {({ errors, touched }) => (
            <Form>
              <Grid container spacing={6}>
                <Grid item xs={6}>
                  <Space>
                    <Typography fontWeight={500}>{i18n('newE.steps.scope')}</Typography>
                    {useAddress ? (
                      <DeprecatedAddress />
                    ) : namespaces ? (
                      <Scope env={env} kind={kind} namespaces={namespaces} scope="spec.selector" modeScope="spec" />
                    ) : (
                      <SkeletonN n={6} />
                    )}
                  </Space>
                </Grid>
                <Grid item xs={6}>
                  <Space>
                    <Typography fontWeight={500}>{i18n('newE.steps.basic')}</Typography>
                    <TextField
                      fast
                      name="metadata.name"
                      label={i18n('common.name')}
                      helperText={
                        errors.metadata?.name && touched.metadata?.name
                          ? errors.metadata.name
                          : i18n(`${inSchedule ? 'newS' : 'newE'}.basic.nameHelper`)
                      }
                      error={errors.metadata?.name && touched.metadata?.name ? true : false}
                    />
                    {inWorkflow && (
                      <TextField
                        fast
                        name="spec.duration"
                        label={i18n('newW.node.deadline')}
                        helperText={
                          errors.spec?.duration && touched.spec?.duration
                            ? errors.spec?.duration
                            : i18n('newW.node.deadlineHelper')
                        }
                        error={errors.spec?.duration && touched.spec?.duration ? true : false}
                      />
                    )}
                    {inSchedule && <ScheduleSpecificFields errors={errors} touched={touched} />}
                    <MoreOptions>
                      {namespaces && (
                        <SelectField
                          name="metadata.namespace"
                          label={i18n('k8s.namespace')}
                          helperText={i18n('newE.basic.namespaceHelper')}
                        >
                          {namespaces.map((n) => (
                            <MenuItem key={n} value={n}>
                              {n}
                            </MenuItem>
                          ))}
                        </SelectField>
                      )}
                      <LabelField
                        name="metadata.labels"
                        label={i18n('k8s.labels')}
                        helperText={i18n('common.isKVHelperText')}
                      />
                      <LabelField
                        name="metadata.annotations"
                        label={i18n('k8s.annotations')}
                        helperText={i18n('common.isKVHelperText')}
                      />
                    </MoreOptions>
                    {!inWorkflow && (
                      <>
                        <Divider />
                        <Scheduler errors={errors} touched={touched} inSchedule={inSchedule} />
                      </>
                    )}
                  </Space>
                  <Box mt={6} textAlign="right">
                    <Button type="submit" variant="contained" color="primary" startIcon={<PublishIcon />}>
                      {i18n('common.submit')}
                    </Button>
                  </Box>
                </Grid>
              </Grid>
            </Form>
          )}
        </Formik>
      </Box>
    </Paper>
  )
}

export default Step2
