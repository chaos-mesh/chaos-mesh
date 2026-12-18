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
import { isPrivilegeError } from '@/api/interceptors'
import { Alert } from '@mui/material'
import { isAxiosError } from 'axios'

import { T } from '@/components/T'

export default function ReadError({ error, denied = false }: { error?: unknown; denied?: boolean }) {
  const missing = isAxiosError(error) && error.response?.status === 404
  const forbidden = denied || isPrivilegeError(error)
  return (
    <Alert severity={forbidden || missing ? 'warning' : 'error'}>
      <T id={forbidden ? 'common.readDenied' : missing ? 'common.readMissing' : 'common.readFailed'} />
    </Alert>
  )
}
