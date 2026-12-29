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
import { type Alert } from '@/zustand/component'
import { type AxiosError, isAxiosError } from 'axios'

import http from './http'

interface ErrorData {
  code: number
  type: string
  message: string
  full_text: string
}

export const isPrivilegeError = (error: unknown) => {
  if (!isAxiosError<ErrorData>(error)) return false
  const type = error.response?.data?.type
  return (
    error.response?.status === 403 ||
    type === 'error.api.no_namespace_privilege' ||
    type === 'error.api.no_cluster_privilege'
  )
}

export const retryRead = (attempt: number, error: unknown) =>
  attempt < 1 && !isPrivilegeError(error) && !(isAxiosError(error) && error.response?.status === 404)

export const applyErrorHandling = ({
  openAlert,
  removeToken,
}: {
  openAlert: (alert: Alert) => void
  removeToken: () => void
}) => {
  http.interceptors.response.use(
    (response) => response,
    (error: AxiosError<ErrorData>) => {
      const data = error.response?.data
      const type = data?.type?.slice(10) // slice(10): error.api.xxx => xxx
      const message = data?.message ?? ''
      const isTokenError =
        error.response?.status === 401 ||
        (type === 'bad_request' && (message.includes('token') || message.includes('Unauthorized'))) ||
        (type === 'internal_server_error' && message.includes('Unauthorized'))

      if (isPrivilegeError(error)) {
        return Promise.reject(error)
      }

      if (isTokenError) {
        openAlert({
          type: 'error',
          message: 'Please check the validity of the token',
        })
        resetAPIAuthentication()
        removeToken()
      } else {
        openAlert({
          type: 'error',
          message: data?.message || 'An unknown error occurred',
        })
      }

      return Promise.reject(error)
    },
  )
}

let tokenInterceptorId: number

interface GCPToken {
  accessToken: string
  expiry: string
}

export const applyAPIAuthentication = (token: string | GCPToken) => {
  if (tokenInterceptorId !== undefined) {
    http.interceptors.request.eject(tokenInterceptorId)
  }

  const headers: {
    Authorization?: string
    'X-Authorization-Method'?: string
    'X-Authorization-AccessToken'?: string
    'X-Authorization-Expiry'?: string
  } =
    typeof token === 'string'
      ? {
          Authorization: `Bearer ${token}`,
        }
      : {
          'X-Authorization-Method': 'gcp',
          'X-Authorization-AccessToken': token.accessToken,
          'X-Authorization-Expiry': token.expiry,
        }

  tokenInterceptorId = http.interceptors.request.use((config) => {
    Object.assign(config.headers, headers)

    return config
  })
}

export const resetAPIAuthentication = () => http.interceptors.request.eject(tokenInterceptorId)

export const isNamespacedRequest = (url: string) =>
  /^\/(archives|events|experiments|schedules|workflows)(\/|$)/.test(url)

const needsDefaultNamespace = (method: string | undefined, url: string) => {
  if (!isNamespacedRequest(url)) return false
  if (method !== 'get' && !url.startsWith('/archives')) return false
  // Event lists supply repeated namespace parameters through their query hooks.
  if (url === '/events' || url === '/events/page') return false
  // Single experiment archives (and schedule/workflow archive reads) are authorized by their stored UID namespace.
  if (/^\/archives\/[^/]+$/.test(url) && url !== '/archives/schedules' && url !== '/archives/workflows') return false
  if (method === 'get' && /^\/archives\/(workflows|schedules)\/[^/]+$/.test(url)) return false
  return true
}

let nsInterceptorId: number

export const applyNSParam = (ns: string) => {
  if (nsInterceptorId !== undefined) {
    http.interceptors.request.eject(nsInterceptorId)
  }

  if (!ns || ns === 'All') return

  nsInterceptorId = http.interceptors.request.use((config) => {
    const url = config.url ?? ''
    if (needsDefaultNamespace(config.method, url) && config.params?.namespace == null) {
      config.params = { ...config.params, namespace: ns }
    }

    return config
  })
}
