/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { updateSystemOption } from '@/features/system-settings/api'
import {
  getOptionValue,
  useSystemOptions,
} from '@/features/system-settings/hooks/use-system-options'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

const PINNED_MODELS_DEFAULT = {
  PinnedModels: [] as string[],
}

export function usePinnedModels() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const optionsQuery = useSystemOptions(isRoot)

  const pinnedModels = useMemo(() => {
    if (!isRoot) return []
    const saved = getOptionValue(optionsQuery.data?.data, PINNED_MODELS_DEFAULT)
    return Array.isArray(saved.PinnedModels)
      ? saved.PinnedModels.filter(
          (item): item is string =>
            typeof item === 'string' && item.trim() !== ''
        )
      : []
  }, [isRoot, optionsQuery.data?.data])

  const saveMutation = useMutation({
    mutationFn: async (nextList: string[]) => {
      requireServerSuccess(
        await updateSystemOption({
          key: 'PinnedModels',
          value: JSON.stringify(nextList),
        })
      )
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['system-options'] })
      void queryClient.invalidateQueries({ queryKey: ['pricing'] })
      toast.success(t('Setting updated successfully'))
    },
    onError: (error) => {
      handleServerError(error, t('Failed to update setting'))
    },
  })

  const togglePinModel = useCallback(
    (modelName: string) => {
      if (!isRoot || saveMutation.isPending) return
      const trimmed = modelName.trim()
      if (!trimmed) return
      const next = pinnedModels.includes(trimmed)
        ? pinnedModels.filter((item) => item !== trimmed)
        : [...pinnedModels, trimmed]
      saveMutation.mutate(next)
    },
    [isRoot, pinnedModels, saveMutation]
  )

  const movePinModel = useCallback(
    (index: number, delta: -1 | 1) => {
      if (!isRoot || saveMutation.isPending) return
      const target = index + delta
      if (target < 0 || target >= pinnedModels.length) return
      const next = [...pinnedModels]
      const [moved] = next.splice(index, 1)
      next.splice(target, 0, moved)
      saveMutation.mutate(next)
    },
    [isRoot, pinnedModels, saveMutation]
  )

  return {
    isRoot,
    pinnedModels,
    isSaving: saveMutation.isPending,
    togglePinModel,
    movePinModel,
  }
}
