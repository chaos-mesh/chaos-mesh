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
import { applyAPIAuthentication, resetAPIAuthentication } from '@/api/interceptors'
import Space from '@/mui-extends/Space'
import { getCommonQueryNamespaces, getGetCommonConfigQueryKey, getGetCommonQueryNamespacesQueryKey } from '@/openapi'
import { useAuthActions, useAuthStore } from '@/zustand/auth'
import { useComponentActions } from '@/zustand/component'
import { useQueryClient } from '@tanstack/react-query'
import { Form, Formik, FormikHelpers } from 'formik'
import { useIntl } from 'react-intl'

import { Submit, TextField } from '@/components/FormField'
import i18n from '@/components/T'

import { validateName } from '@/lib/formikhelpers'

export interface TokenFormValues {
  name: string
  token: string
}

interface TokenProps {
  onSubmitCallback?: (values: TokenFormValues) => void
}

const Token: ReactFCWithChildren<TokenProps> = ({ onSubmitCallback }) => {
  const intl = useIntl()
  const queryClient = useQueryClient()
  const validateToken = (value: string) => {
    if (value === '') {
      return i18n('settings.addToken.tokenValidation', intl)
    }
  }

  const { setAlert } = useComponentActions()
  const tokens = useAuthStore((state) => state.tokens)
  const { setTokens, setTokenName } = useAuthActions()

  const saveToken = (values: TokenFormValues) => {
    setTokens([...tokens, values])
    setTokenName(values.name)
  }

  const submitToken = (values: TokenFormValues, { setFieldError, resetForm }: FormikHelpers<TokenFormValues>) => {
    if (tokens.some((token) => token.name === values.name)) {
      setAlert({
        type: 'warning',
        message: i18n('settings.addToken.duplicateDesc', intl),
      })

      return
    }

    applyAPIAuthentication(values.token)

    return getCommonQueryNamespaces()
      .then((scope) => {
        // Keep the deployment config, but never reuse data from a previous login.
        queryClient.removeQueries({
          predicate: ({ queryKey }) =>
            queryKey[0] !== getGetCommonConfigQueryKey()[0] && queryKey[0] !== getGetCommonQueryNamespacesQueryKey()[0],
        })
        queryClient.setQueryData(getGetCommonQueryNamespacesQueryKey(), scope)
        saveToken(values)
        onSubmitCallback?.(values)
        resetForm()
      })
      .catch((error) => {
        setFieldError('token', error.response?.data?.message || i18n('common.namespaceError', intl))
        resetAPIAuthentication()
      })
  }

  return (
    <Formik initialValues={{ name: '', token: '' }} onSubmit={submitToken}>
      {({ errors, touched }) => (
        <Form>
          <Space>
            <TextField
              name="name"
              label={i18n('common.name')}
              validate={validateName(i18n('settings.addToken.nameValidation', intl))}
              helperText={errors.name && touched.name ? errors.name : i18n('settings.addToken.nameHelper')}
              error={errors.name && touched.name ? true : false}
            />
            <TextField
              name="token"
              label={i18n('settings.addToken.token')}
              multiline
              rows={12}
              validate={validateToken}
              helperText={errors.token && touched.token ? errors.token : i18n('settings.addToken.tokenHelper')}
              error={errors.token && touched.token ? true : false}
            />
          </Space>
          <Submit fullWidth />
        </Form>
      )}
    </Formik>
  )
}

export default Token
