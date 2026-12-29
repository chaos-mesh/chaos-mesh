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
import { applyAPIAuthentication, applyErrorHandling } from '@/api/interceptors'
import { Stale } from '@/api/queryUtils'
import ConfirmDialog from '@/mui-extends/ConfirmDialog'
import Loading from '@/mui-extends/Loading'
import { useGetCommonChaosAvailableNamespaces, useGetCommonConfig, useGetCommonQueryNamespaces } from '@/openapi'
import { useAuthActions, useAuthStore } from '@/zustand/auth'
import { useComponentActions, useComponentStore } from '@/zustand/component'
import {
  Alert,
  Box,
  BoxProps,
  Button,
  Container,
  CssBaseline,
  Divider,
  Portal,
  Snackbar,
  useMediaQuery,
  useTheme,
} from '@mui/material'
import { styled } from '@mui/material/styles'
import Cookies from 'js-cookie'
import { lazy, useEffect, useMemo, useState } from 'react'
import { Link, Outlet, useMatch } from 'react-router'

import { T } from '@/components/T'
import { TokenFormValues } from '@/components/Token'

import insertCommonStyle from '@/lib/d3/insertCommonStyle'
import LS from '@/lib/localStorage'

import Navbar from './Navbar'
import { closedWidth, openedWidth } from './Sidebar'
import Sidebar from './Sidebar'

const Auth = lazy(() => import('./Auth'))

const createTitles: Record<string, string> = {
  '/experiments': 'newE.title',
  '/schedules': 'newS.title',
  '/workflows': 'newW.title',
}

const Root = styled(Box, {
  shouldForwardProp: (prop) => prop !== 'open',
})<BoxProps & { open: boolean }>(({ theme, open }) => ({
  position: 'relative',
  width: `calc(100% - ${open ? openedWidth : closedWidth}px)`,
  height: '100vh',
  marginLeft: open ? openedWidth : closedWidth,
  transition: theme.transitions.create(['width', 'margin'], {
    easing: theme.transitions.easing.sharp,
    duration: theme.transitions.duration[open ? 'enteringScreen' : 'leavingScreen'],
  }),
  [theme.breakpoints.down('sm')]: {
    minWidth: theme.breakpoints.values.md,
  },
}))

const TopContainer = () => {
  const theme = useTheme()

  const alert = useComponentStore((state) => state.alert)
  const alertOpen = useComponentStore((state) => state.alertOpen)
  const confirm = useComponentStore((state) => state.confirm)
  const confirmOpen = useComponentStore((state) => state.confirmOpen)
  const { setAlert, setAlertOpen, setConfirmOpen } = useComponentActions()
  const authOpen = useAuthStore((state) => state.authOpen)
  const namespace = useAuthStore((state) => state.namespace)
  const settings = useMatch('/settings')
  const detail = useMatch('/:resource/:uuid')
  const listPath = useMatch('/:resource')?.pathnameBase
  const createTitle = listPath && createTitles[listPath]
  const create = useMatch('/:resource/new')
  const { setAuthOpen, setNamespace, setTokenName, setTokens, removeToken } = useAuthActions()

  // Sidebar related
  const miniSidebar = LS.get('mini-sidebar') === 'y'
  const [openDrawer, setOpenDrawer] = useState(!miniSidebar)
  const handleDrawerToggle = () => {
    setOpenDrawer(!openDrawer)
    LS.set('mini-sidebar', openDrawer ? 'y' : 'n')
  }

  const [loading, setLoading] = useState(true)

  const { data } = useGetCommonConfig({
    query: {
      staleTime: Stale.DAY,
    },
  })

  useEffect(() => {
    /**
     * Set authorization (RBAC token / GCP) for API use.
     */
    function setAuth() {
      // GCP
      const accessToken = Cookies.get('access_token')
      const expiry = Cookies.get('expiry')

      if (accessToken && expiry) {
        const token = {
          accessToken,
          expiry,
        }

        applyAPIAuthentication(token)
        setTokenName('gcp')

        return
      }

      const token = LS.get('token')
      const tokenName = LS.get('token-name')

      if (token && tokenName) {
        const tokens: TokenFormValues[] = JSON.parse(token)
        const activeToken = tokens.find(({ name }) => name === tokenName)

        if (activeToken && activeToken.token) {
          applyAPIAuthentication(activeToken.token)
          setTokens(tokens)
          setTokenName(tokenName)
        } else {
          setAuthOpen(true)
        }
      } else {
        setAuthOpen(true)
      }
    }

    if (data) {
      if (data.security_mode) {
        setAuth()
      }

      setLoading(false)
    }
  }, [data, setAuthOpen, setTokenName, setTokens])

  useEffect(() => {
    applyErrorHandling({ openAlert: setAlert, removeToken })
    insertCommonStyle()
  }, [removeToken, setAlert])

  const signedIn = !loading && !authOpen
  const { data: scope, isError } = useGetCommonQueryNamespaces({
    query: { enabled: signedIn, staleTime: Infinity, retry: false },
  })
  const options = useMemo(() => {
    if (!scope || authOpen) return []
    return scope.all ? ['All', ...scope.namespaces] : scope.namespaces
  }, [scope, authOpen])

  useEffect(() => {
    if (!options.length) return
    const saved = LS.get('global-namespace')
    setNamespace(saved && options.includes(saved) ? saved : options[0])
  }, [options, setNamespace])

  const ready = options.includes(namespace)
  const noAccess = scope && options.length === 0

  // Creation targets follow the deployment scope, independently of list permissions.
  const { data: targets, isError: targetError } = useGetCommonChaosAvailableNamespaces({
    query: { enabled: signedIn && !!create, staleTime: Stale.DAY },
  })
  const createReady = targets && (ready || noAccess)
  // UID reads are authorized independently of collection access.
  const pageReady =
    ready ||
    (noAccess && detail && ['experiments', 'schedules', 'workflows', 'archives'].includes(detail.params.resource!))
  const showPage = signedIn && (settings || (create ? createReady : pageReady))
  const namespaceError = isError || (create && targetError)

  const isTabletScreen = useMediaQuery(theme.breakpoints.down('md'))
  useEffect(() => {
    if (isTabletScreen) {
      setOpenDrawer(false)
    }
  }, [isTabletScreen])

  return (
    <>
      <CssBaseline />
      <Root open={openDrawer}>
        <Sidebar open={openDrawer} />
        <Box component="main" sx={{ display: 'flex', flexDirection: 'column', height: '100vh' }}>
          <Navbar
            key={namespace}
            namespaces={ready ? options : []}
            openDrawer={openDrawer}
            handleDrawerToggle={handleDrawerToggle}
          />
          <Divider />

          <Container maxWidth="xl" disableGutters sx={{ flexGrow: 1, p: 6 }}>
            {showPage ? (
              <Outlet key={namespace} />
            ) : signedIn && (namespaceError || (noAccess && !create)) ? (
              <Alert
                severity="warning"
                action={
                  noAccess &&
                  createTitle && (
                    <Button component={Link} to={listPath + '/new'} color="inherit" size="small">
                      <T id={createTitle} />
                    </Button>
                  )
                }
              >
                <T id={namespaceError ? 'common.namespaceError' : 'common.noNamespaces'} />
              </Alert>
            ) : (
              <Loading />
            )}
          </Container>
        </Box>
      </Root>

      <Auth open={authOpen} />

      <Portal>
        <Snackbar
          anchorOrigin={{
            vertical: 'bottom',
            horizontal: 'center',
          }}
          autoHideDuration={6000}
          open={alertOpen}
          onClose={() => setAlertOpen(false)}
        >
          <Alert severity={alert.type} onClose={() => setAlertOpen(false)}>
            {alert.message}
          </Alert>
        </Snackbar>
      </Portal>

      <Portal>
        <ConfirmDialog
          open={confirmOpen}
          close={() => setConfirmOpen(false)}
          title={confirm.title}
          description={confirm.description}
          onConfirm={confirm.handle}
        />
      </Portal>
    </>
  )
}

export default TopContainer
