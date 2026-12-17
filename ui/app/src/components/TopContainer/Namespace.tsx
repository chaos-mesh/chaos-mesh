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
import { isNamespacedRequest } from '@/api/interceptors'
import Paper from '@/mui-extends/Paper'
import { useAuthStore } from '@/zustand/auth'
import { Autocomplete, TextField } from '@mui/material'
import { useQueryClient } from '@tanstack/react-query'

import i18n from '@/components/T'

const Namespace = ({ options }: { options: string[] }) => {
  const queryClient = useQueryClient()
  const namespace = useAuthStore((state) => state.namespace)
  const setNamespace = useAuthStore((state) => state.actions.setNamespace)

  return (
    <Autocomplete
      className="tutorial-namespace"
      sx={{ minWidth: 180 }}
      value={namespace}
      options={options}
      onChange={(_, ns) => {
        // Generated query keys do not include the namespace added by the interceptor.
        queryClient.removeQueries({ predicate: ({ queryKey }) => isNamespacedRequest(String(queryKey[0])) })
        setNamespace(ns)
      }}
      disableClearable
      renderInput={(params) => <TextField {...params} size="small" label={i18n('common.chooseNamespace')} />}
      PaperComponent={(props) => <Paper {...props} sx={{ p: 0 }} />}
    />
  )
}

export default Namespace
