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
import { useQuery } from '@tanstack/react-query'
import type { PaginationState } from '@tanstack/react-table'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getAffInvitees } from '../api'
import { AFF_QUERY_KEYS } from '../constants'
import type { AffInvitee } from '../types'

/** Invitee list: masked name, registration time and contributed rebate. */
export function InviteeTable() {
  const { t } = useTranslation()
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })

  const columns = useMemo(
    () => [
      {
        accessorKey: 'username',
        header: t('Invitee'),
        cell: ({ row }: { row: { original: AffInvitee } }) => (
          <span className='font-mono text-xs'>{row.original.username}</span>
        ),
      },
      {
        accessorKey: 'created_at',
        header: t('Registered at'),
        cell: ({ row }: { row: { original: AffInvitee } }) => (
          <span className='text-muted-foreground text-xs tabular-nums'>
            {formatTimestamp(row.original.created_at)}
          </span>
        ),
      },
      {
        accessorKey: 'rebate_quota',
        header: t('Contributed rebate'),
        cell: ({ row }: { row: { original: AffInvitee } }) => (
          <span className='tabular-nums'>
            {formatQuota(row.original.rebate_quota)}
          </span>
        ),
      },
      {
        accessorKey: 'frozen_quota',
        header: t('Frozen'),
        cell: ({ row }: { row: { original: AffInvitee } }) => (
          <span className='text-muted-foreground tabular-nums'>
            {formatQuota(row.original.frozen_quota)}
          </span>
        ),
      },
    ],
    [t]
  )

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      ...AFF_QUERY_KEYS.invitees,
      pagination.pageIndex + 1,
      pagination.pageSize,
    ],
    queryFn: async () => {
      const result = requireServerSuccess(
        await getAffInvitees({
          page: pagination.pageIndex + 1,
          pageSize: pagination.pageSize,
        })
      )
      return {
        items: result.data?.items ?? [],
        total: result.data?.total ?? 0,
      }
    },
    placeholderData: (previousData) => previousData,
  })

  const { table } = useDataTable({
    data: data?.items ?? [],
    columns,
    pagination,
    onPaginationChange: setPagination,
    manualPagination: true,
    totalCount: data?.total ?? 0,
  })

  return (
    <DataTablePage
      table={table}
      columns={columns}
      isLoading={isLoading}
      isFetching={isFetching}
      toolbar={null}
      hideMobile
      paginationInFooter={false}
      emptyTitle={t('No invitees yet')}
      emptyDescription={t(
        'Share your invitation link to start earning rebates from your friends’ usage.'
      )}
      skeletonKeyPrefix='aff-invitees-skeleton'
    />
  )
}
