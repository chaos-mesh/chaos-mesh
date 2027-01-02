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
import Space from '@/mui-extends/Space'
import { useAuthStore } from '@/zustand/auth'
import { useExperimentActions } from '@/zustand/experiment'
import TabContext from '@mui/lab/TabContext'
import TabList from '@mui/lab/TabList'
import TabPanel from '@mui/lab/TabPanel'
import { Box } from '@mui/material'
import Tab from '@mui/material/Tab'
import { forwardRef, useImperativeHandle, useState } from 'react'

import i18n from '@/components/T'

import { parseYAML } from '@/lib/formikhelpers'

import ByYAML from './ByYAML'
import LoadFrom from './LoadFrom'
import Step1 from './Step1'
import Step2 from './Step2'
import Step3 from './Step3'

type PanelType = 'initial' | 'existing' | 'yaml'

export interface NewExperimentHandles {
  setPanel: React.Dispatch<React.SetStateAction<PanelType>>
}

interface NewExperimentProps {
  onSubmit?: (parsedValues: any) => void
  loadFrom?: boolean
  inWorkflow?: boolean
  inSchedule?: boolean
}

const NewExperiment: React.ForwardRefRenderFunction<NewExperimentHandles, NewExperimentProps> = (
  { onSubmit, loadFrom = true, inWorkflow, inSchedule },
  ref,
) => {
  const canLoadExisting = useAuthStore((state) => !!state.namespace)
  const { setExternalExp } = useExperimentActions()

  const [panel, setPanel] = useState<PanelType>('initial')

  useImperativeHandle(ref, () => ({
    setPanel,
  }))

  const onChange = (_: any, newValue: PanelType) => {
    setPanel(newValue)
  }

  const fillExperiment = (original: any) => {
    const { env, data } = parseYAML(original)
    const { kind, basic, spec } = data
    if (panel === 'existing' && env === 'physic' && 'uid' in basic.spec) {
      delete basic.spec.uid
    }

    let action = spec.action ?? ''
    if (kind === 'HTTPChaos') {
      // HTTPChaos stores the target and operation separately.
      const operation = ['abort', 'delay', 'replace', 'patch'].find((key) => spec[key])
      if (operation && spec.target) action = `${spec.target.toLowerCase()}-${operation}`
    }

    setExternalExp({
      env,
      kindAction: [kind, action],
      spec,
      basic,
    })

    setPanel('initial')
  }

  return (
    <TabContext value={panel}>
      {loadFrom && (
        <Box sx={{ borderBottom: 1, borderColor: 'divider' }}>
          <TabList onChange={onChange}>
            <Tab label={i18n(`${inSchedule ? 'newS' : 'newE'}.title`)} value="initial" />
            {canLoadExisting && <Tab label={i18n('newE.loadFrom')} value="existing" />}
            <Tab label={i18n('newE.byYAML')} value="yaml" />
          </TabList>
        </Box>
      )}
      <TabPanel value="initial" sx={{ p: 0, pt: 6 }}>
        <Space spacing={6}>
          <Step1 />
          <Step2 inWorkflow={inWorkflow} inSchedule={inSchedule} />
          <Step3 onSubmit={onSubmit ? onSubmit : undefined} inSchedule={inSchedule} />
        </Space>
      </TabPanel>
      <TabPanel value="existing" sx={{ p: 0, pt: 6 }}>
        {loadFrom && <LoadFrom callback={fillExperiment} inSchedule={inSchedule} inWorkflow={inWorkflow} />}
      </TabPanel>
      <TabPanel value="yaml" sx={{ p: 0, pt: 6 }}>
        <ByYAML callback={fillExperiment} />
      </TabPanel>
    </TabContext>
  )
}

export default forwardRef(NewExperiment)
