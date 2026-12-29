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
import { useReadAccess } from '@/api/readAccess'
import Paper from '@/mui-extends/Paper'
import Tooltip from '@/mui-extends/Tooltip'
import {
  useGetArchives,
  useGetArchivesSchedules,
  useGetArchivesWorkflows,
  useGetExperiments,
  useGetSchedules,
  useGetWorkflows,
} from '@/openapi'
import type { CoreWorkflowMeta, TypesArchive, TypesExperiment, TypesSchedule } from '@/openapi/index.schemas'
import FingerprintIcon from '@mui/icons-material/Fingerprint'
import HelpOutlineIcon from '@mui/icons-material/HelpOutline'
import ScheduleIcon from '@mui/icons-material/Schedule'
import SearchIcon from '@mui/icons-material/Search'
import {
  Autocomplete,
  Box,
  ChipProps,
  CircularProgress,
  InputAdornment,
  Chip as MUIChip,
  TextField,
  Typography,
} from '@mui/material'
import { styled } from '@mui/material/styles'
import _ from 'lodash'
import { useState } from 'react'
import { useIntl } from 'react-intl'
import { useNavigate } from 'react-router'

import i18n from '@/components/T'

import { format } from '@/lib/luxon'
import search from '@/lib/search'

const PREFIX = 'Search'

const classes = {
  tooltip: `${PREFIX}-tooltip`,
  chipContainer: `${PREFIX}-chipContainer`,
}

const StyledPaper = styled(Paper)(({ theme }) => ({
  [`& .${classes.tooltip}`]: {
    marginBottom: 0,
    paddingLeft: theme.spacing(3),
    '& > li': {
      marginTop: theme.spacing(1.5),
    },
  },

  [`& .${classes.chipContainer}`]: {
    display: 'flex',
    flexWrap: 'wrap',
    '& > *': {
      margin: theme.spacing(0.75),
      marginLeft: 0,
    },
  },
}))

const Chip = (props: ChipProps) => <MUIChip {...props} variant="outlined" size="small" />

type OptionCategory = CoreWorkflowMeta | TypesSchedule | TypesExperiment | TypesArchive
type Option = OptionCategory & { is?: string }

// Disabled queries can still have cached data. Only use current, successful responses.
function rows<T>(enabled: boolean, source: { isSuccess: boolean; isFetching: boolean; data?: T[] }) {
  return enabled && source.isSuccess && !source.isFetching ? (source.data ?? []) : []
}

const Search: ReactFCWithChildren = () => {
  const navigate = useNavigate()
  const intl = useIntl()

  const [open, setOpen] = useState(false)
  const [term, setTerm] = useState('')
  const access = useReadAccess()
  const query = (enabled: boolean) => ({ query: { enabled: open && enabled, retry: false } })
  const workflows = useGetWorkflows(undefined, query(access.workflow))
  const schedules = useGetSchedules(undefined, query(access.schedule))
  const experiments = useGetExperiments(undefined, query(access.experiment))
  const archives = useGetArchives(undefined, query(access.experiment))
  const archivedSchedules = useGetArchivesSchedules(undefined, query(access.schedule))
  const archivedWorkflows = useGetArchivesWorkflows(undefined, query(access.workflow))
  const sources = [
    ...(access.workflow ? [workflows, archivedWorkflows] : []),
    ...(access.schedule ? [schedules, archivedSchedules] : []),
    ...(access.experiment ? [experiments, archives] : []),
  ]
  const loading = open && ((!access.ready && !access.error) || sources.some((source) => source.isFetching))
  const failed = !!access.error || sources.some((source) => source.isError)
  const options: Option[] = []
  if (open) {
    const result = search(
      {
        workflows: rows(access.workflow, workflows).map((d) => ({ ...d, is: 'workflow', kind: 'Workflow' })),
        schedules: rows(access.schedule, schedules).map((d) => ({ ...d, is: 'schedule' })),
        experiments: rows(access.experiment, experiments).map((d) => ({ ...d, is: 'experiment' })),
        archives: [
          ...rows(access.experiment, archives),
          ...rows(access.schedule, archivedSchedules).map((d) => ({ ...d, kind: 'Schedule' })),
          ...rows(access.workflow, archivedWorkflows),
        ].map((d) => ({ ...d, is: 'archive' })),
      },
      term,
    )
    options.push(...result.workflows, ...result.schedules, ...result.experiments, ...result.archives)
  }

  const groupBy = (option: Option) => i18n(`${option.is}s.title`, intl)
  const getOptionLabel = (option: Option) => option.name!
  const isOptionEqualToValue = (option: Option, value: Option) => option.uid === value.uid
  const filterOptions = (options: Option[]) => options

  const determineKind = (option: Option) => (option.is === 'workflow' ? 'Workflow' : (option as any).kind)
  const determineLink = (uuid: uuid, type: Option['is'], kind: string) => {
    let link = `/${type}s/${uuid}`

    switch (type) {
      case 'archive':
        switch (kind) {
          case 'Workflow':
          case 'Schedule':
            link = `${link}?kind=${kind.toLowerCase()}`
            break
          default:
            link = `${link}?kind=experiment`
            break
        }
        break
    }

    return link
  }

  const renderOption = (props: any, option: Option) => {
    const type = option.is

    const uuid = option.uid!
    const name = option.name
    const kind = determineKind(option)
    const time = option.created_at!

    const onClick = () => {
      navigate(determineLink(uuid, type, kind))
      setOpen(false)
    }

    return (
      <li {...props} onClick={onClick}>
        <Box>
          <Typography variant="subtitle1" gutterBottom>
            {name}
          </Typography>
          <div className={classes.chipContainer}>
            <Chip color="primary" icon={<FingerprintIcon />} label={_.truncate(uuid)} title={uuid} />
            <Chip label={kind} />
            <Chip icon={<ScheduleIcon />} label={format(time)} />
          </div>
        </Box>
      </li>
    )
  }

  const onChange = (_: any, value: Option, reason: string) => {
    if (reason === 'selectOption') {
      navigate(determineLink(value.uid!, value.is, determineKind(value!)))
    }
  }

  const onInputChange = (_: any, newVal: string, reason: string) => {
    if (reason !== 'reset') {
      setTerm(newVal)
      setOpen(!!newVal)
    }
  }

  return (
    <Autocomplete
      sx={{ minWidth: 360 }}
      className="tutorial-search"
      size="small"
      open={open}
      onClose={() => setOpen(false)}
      loading={loading}
      loadingText={i18n('search.result.acquiring')}
      noOptionsText={i18n(failed ? 'common.searchFailed' : 'search.result.noResult')}
      options={options}
      groupBy={groupBy}
      getOptionLabel={getOptionLabel}
      isOptionEqualToValue={isOptionEqualToValue}
      filterOptions={filterOptions}
      renderOption={renderOption}
      onChange={onChange}
      onInputChange={onInputChange}
      renderInput={(params) => (
        <TextField
          {...params}
          label={i18n('search.placeholder')}
          helperText={open && failed && options.length > 0 ? i18n('common.searchFailed') : undefined}
          InputProps={{
            ...params.InputProps,
            startAdornment: (
              <InputAdornment position="start">
                <SearchIcon />
              </InputAdornment>
            ),
            endAdornment: (
              <>
                {loading ? <CircularProgress color="inherit" size={15} /> : null}
                <InputAdornment position="end">
                  <Tooltip
                    title={
                      <Typography variant="body2" component="div">
                        {i18n('search.tip.title')}
                        <ul className={classes.tooltip}>
                          <li>{i18n('search.tip.namespace')}</li>
                          <li>{i18n('search.tip.kind')}</li>
                        </ul>
                      </Typography>
                    }
                  >
                    <HelpOutlineIcon />
                  </Tooltip>
                </InputAdornment>
              </>
            ),
          }}
        />
      )}
      PaperComponent={(props) => <StyledPaper {...props} sx={{ p: 0 }} />}
      disableClearable
    />
  )
}

export default Search
