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
import { useEventList } from '@/api/events'
import { retryRead } from '@/api/interceptors'
import { useReadAccess } from '@/api/readAccess'
import Paper from '@/mui-extends/Paper'
import PaperTop from '@/mui-extends/PaperTop'
import { useGetExperiments, useGetSchedules, useGetWorkflows } from '@/openapi'
import AccountTreeOutlinedIcon from '@mui/icons-material/AccountTreeOutlined'
import ArrowBackOutlinedIcon from '@mui/icons-material/ArrowBackOutlined'
import ArrowForwardOutlinedIcon from '@mui/icons-material/ArrowForwardOutlined'
import ScheduleIcon from '@mui/icons-material/Schedule'
import ScienceOutlinedIcon from '@mui/icons-material/ScienceOutlined'
import { Box, Grid, Grow, IconButton, Typography } from '@mui/material'
import { useTheme } from '@mui/material/styles'
import { TourProvider } from '@reactour/tour'
import { useState } from 'react'
import type { ReactNode } from 'react'

import EventsChart from '@/components/EventsChart'
import EventsTimeline from '@/components/EventsTimeline'
import NotFound from '@/components/NotFound'
import ReadError from '@/components/ReadError'
import i18n from '@/components/T'

import TotalStatus from './TotalStatus'
import Welcome from './Welcome'

const NumPanel: ReactFCWithChildren<{ title: ReactNode; num?: ReactNode; background: ReactNode }> = ({
  title,
  num,
  background,
}) => (
  <Paper sx={{ overflow: 'hidden' }}>
    <PaperTop title={title} />
    <Box mt={6}>
      <Typography component="div" variant="h4">
        {num}
      </Typography>
    </Box>
    <Box position="absolute" bottom={-18} right={12}>
      {background}
    </Box>
  </Paper>
)

export default function Dashboard() {
  const theme = useTheme()
  const [animationDone, setAnimationDone] = useState(false)
  const steps = [
    {
      selector: '.tutorial-dashboard',
      content: i18n('dashboard.tutorial.steps.dashboard'),
    },
    {
      selector: '.tutorial-workflows',
      content: i18n('dashboard.tutorial.steps.workflows'),
    },
    {
      selector: '.tutorial-schedules',
      content: i18n('dashboard.tutorial.steps.schedules'),
    },
    {
      selector: '.tutorial-experiments',
      content: i18n('dashboard.tutorial.steps.experiments'),
    },
    {
      selector: '.tutorial-events',
      content: i18n('dashboard.tutorial.steps.events'),
    },
    {
      selector: '.tutorial-archives',
      content: i18n('dashboard.tutorial.steps.archives'),
    },
    {
      selector: '.tutorial-newW',
      content: i18n('dashboard.tutorial.steps.newW'),
    },
    {
      selector: '.tutorial-newS',
      content: i18n('dashboard.tutorial.steps.newS'),
    },
    {
      selector: '.tutorial-newE',
      content: i18n('dashboard.tutorial.steps.newE'),
    },
    {
      selector: '.tutorial-search',
      content: i18n('dashboard.tutorial.steps.search'),
    },
    {
      selector: '.tutorial-namespace',
      content: i18n('dashboard.tutorial.steps.namespace'),
    },
    {
      selector: '.tutorial-end',
      content: i18n('dashboard.tutorial.steps.end'),
    },
  ]

  const access = useReadAccess()
  const { data: experiments, error: experimentError } = useGetExperiments(undefined, {
    query: { enabled: access.experiment, retry: retryRead },
  })
  const { data: schedules, error: scheduleError } = useGetSchedules(undefined, {
    query: { enabled: access.schedule, retry: retryRead },
  })
  const { data: workflows, error: workflowError } = useGetWorkflows(undefined, {
    query: { enabled: access.workflow, retry: retryRead },
  })
  const { data: events, error: eventError } = useEventList()

  const count = (allowed: boolean, items: unknown[] | undefined, error: unknown) => {
    if (access.ready && !allowed) return '—'
    if (error) return <ReadError error={error} />
    return items?.length
  }

  return (
    <TourProvider
      steps={steps}
      styles={{
        popover: (base) => ({
          ...base,
          '--reactour-accent': theme.palette.primary.main,
          background: theme.palette.background.default,
          borderRadius: theme.shape.borderRadius,
        }),
      }}
      prevButton={({ setCurrentStep }) => (
        <IconButton onClick={() => setCurrentStep((s) => s + 1)}>
          <ArrowBackOutlinedIcon />
        </IconButton>
      )}
      nextButton={({ setCurrentStep }) => (
        <IconButton onClick={() => setCurrentStep((s) => s + 1)}>
          <ArrowForwardOutlinedIcon />
        </IconButton>
      )}
      showCloseButton={false}
    >
      <Grow in={true} style={{ transformOrigin: '0 0 0' }} onEntered={() => setAnimationDone(true)}>
        <Grid container spacing={6}>
          <Grid container spacing={6} alignContent="flex-start" item xs={12} lg={8}>
            <Grid item xs={4}>
              <NumPanel
                title={i18n('experiments.title')}
                num={count(access.experiment, experiments, experimentError)}
                background={<ScienceOutlinedIcon color="primary" style={{ fontSize: '3em' }} />}
              />
            </Grid>
            <Grid item xs={4}>
              <NumPanel
                title={i18n('schedules.title')}
                num={count(access.schedule, schedules, scheduleError)}
                background={<ScheduleIcon color="primary" style={{ fontSize: '3em' }} />}
              />
            </Grid>
            <Grid item xs={4}>
              <NumPanel
                title={i18n('workflows.title')}
                num={count(access.workflow, workflows, workflowError)}
                background={<AccountTreeOutlinedIcon color="primary" style={{ fontSize: '3em' }} />}
              />
            </Grid>
            <Grid item xs={12}>
              {access.ready && (!access.schedule || !access.workflow || !access.experiment) && (
                <Typography variant="body2">{i18n('common.unavailableCounts')}</Typography>
              )}
              <Welcome />
            </Grid>
            <Grid item xs={12}>
              <Paper>
                <PaperTop title={i18n('common.timeline')} boxProps={{ mb: 3 }} />
                {eventError ? (
                  <ReadError error={eventError} />
                ) : (
                  events &&
                  (animationDone ? (
                    <EventsChart events={events} position="relative" height={300} />
                  ) : (
                    <Box height={300} />
                  ))
                )}
              </Paper>
            </Grid>
          </Grid>

          <Grid container spacing={6} alignContent="flex-start" item xs={12} lg={4}>
            <Grid item xs={12}>
              <Paper>
                <PaperTop title={i18n('dashboard.totalStatus')} boxProps={{ sx: { mb: 3 } }} />
                {access.error || experimentError ? (
                  <ReadError error={access.error || experimentError} />
                ) : access.ready && !access.experiment ? (
                  <ReadError denied />
                ) : (
                  experiments &&
                  (animationDone ? (
                    <TotalStatus position="relative" height={experiments.length > 0 ? 300 : '100%'} />
                  ) : (
                    <Box height={experiments.length > 0 ? 300 : '100%'}>
                      {experiments.length === 0 && <NotFound>{i18n('experiments.notFound')}</NotFound>}
                    </Box>
                  ))
                )}
              </Paper>
            </Grid>
            <Grid item xs={12}>
              {!eventError && events && (
                <EventsTimeline
                  events={events.slice(0, 6)}
                  paperProps={{
                    title: i18n('dashboard.recent'),
                  }}
                />
              )}
            </Grid>
          </Grid>
        </Grid>
      </Grow>
    </TourProvider>
  )
}
