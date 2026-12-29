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
import type { ColumnFiltersState, PaginationState } from '@tanstack/react-table'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { Badge } from '@/components/ui/badge'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getAffRebates } from '../api'
import {
  AFF_QUERY_KEYS,
  REBATE_STATUSES,
  REBATE_STATUS_LABELS,
} from '../constants'
import type { AffRebate, RebateStatus } from '../types'

const STATUS_BADGE_VARIANT: Record<
  RebateStatus,
  'default' | 'secondary' | 'destructive' | 'outline'
> = {
  frozen: 'secondary',
  available: 'default',
  reversed: 'outline',
  cancelled: 'destructive',
}

/** Rebate ledger of the current user, filterable by status. */
export function RebateTable() {
  const { t } = useTranslation()
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([])
  const statusFilter =
    (columnFilters.find((filter) => filter.id === 'status')?.value as
      | string[]
      | undefined)?.[0] ?? ''

  const statusOptions = useMemo(
    () =>
      REBATE_STATUSES.map((status) => ({
        label: t(REBATE_STATUS_LABELS[status]),
        value: status,
      })),
    [t]
  )

  const columns = useMemo(
    () => [
      {
        accessorKey: 'created_at',
        header: t('Time'),
        cell: ({ row }: { row: { original: AffRebate } }) => (
          <span className='text-muted-foreground text-xs tabular-nums'>
            {formatTimestamp(row.original.created_at)}
          </span>
        ),
      },
      {
        accessorKey: 'invitee',
        header: t('Invitee'),
        cell: ({ row }: { row: { original: AffRebate } }) => (
          <span className='font-mono text-xs'>{row.original.invitee || '-'}</span>
        ),
      },
      {
        accessorKey: 'consume_quota',
        header: t('Consumed'),
        cell: ({ row }: { row: { original: AffRebate } }) => (
          <span className='tabular-nums'>
            {formatQuota(row.original.consume_quota)}
          </span>
        ),
      },
      {
        accessorKey: 'ratio',
        header: t('Rebate ratio'),
        cell: ({ row }: { row: { original: AffRebate } }) => (
          <span className='text-muted-foreground tabular-nums'>
            {row.original.ratio}%
          </span>
        ),
      },
      {
        accessorKey: 'rebate_quota',
        header: t('Rebate'),
        cell: ({ row }: { row: { original: AffRebate } }) => (
          <span className='tabular-nums'>
            {formatQuota(
              Math.max(row.original.rebate_quota - row.original.reversed_quota, 0)
            )}
          </span>
        ),
      },
      {
        accessorKey: 'status',
        header: t('Status'),
        cell: ({ row }: { row: { original: AffRebate } }) => (
          <Badge variant={STATUS_BADGE_VARIANT[row.original.status]}>
            {t(REBATE_STATUS_LABELS[row.original.status])}
          </Badge>
        ),
      },
    ],
    [t]
  )

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      ...AFF_QUERY_KEYS.rebates,
      pagination.pageIndex + 1,
      pagination.pageSize,
      statusFilter,
    ],
    queryFn: async () => {
      const result = requireServerSuccess(
        await getAffRebates({
          page: pagination.pageIndex + 1,
          pageSize: pagination.pageSize,
          status: statusFilter,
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
    columnFilters,
    onColumnFiltersChange: setColumnFilters,
    manualPagination: true,
    manualFiltering: true,
    totalCount: data?.total ?? 0,
  })

  return (
    <DataTablePage
      table={table}
      columns={columns}
      isLoading={isLoading}
      isFetching={isFetching}
      hideMobile
      paginationInFooter={false}
      emptyTitle={t('No rebate records yet')}
      emptyDescription={t(
        'Rebate entries appear after your invitees use the service.'
      )}
      skeletonKeyPrefix='aff-rebates-skeleton'
      toolbarProps={{
        customSearch: null,
        filters: [
          {
            columnId: 'status',
            title: t('Status'),
            options: statusOptions,
            singleSelect: true,
          },
        ],
      }}
    />
  )
}
