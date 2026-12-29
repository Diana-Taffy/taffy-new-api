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
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getAdminRebates } from '@/features/invite/api'
import {
  AFF_QUERY_KEYS,
  REBATE_STATUSES,
  REBATE_STATUS_LABELS,
} from '@/features/invite/constants'
import type { AdminRebate, RebateStatus } from '@/features/invite/types'

const STATUS_BADGE_VARIANT: Record<
  RebateStatus,
  'default' | 'secondary' | 'destructive' | 'outline'
> = {
  frozen: 'secondary',
  available: 'default',
  reversed: 'outline',
  cancelled: 'destructive',
}

/** Site-wide rebate ledger with inviter / invitee / status filters. */
export function RebatesTable() {
  const { t } = useTranslation()
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([])
  const [inviterInput, setInviterInput] = useState('')
  const [inviteeInput, setInviteeInput] = useState('')
  const [inviterId, setInviterId] = useState<number | undefined>()
  const [inviteeId, setInviteeId] = useState<number | undefined>()
  const statusFilter =
    (columnFilters.find((filter) => filter.id === 'status')?.value as
      | string[]
      | undefined)?.[0] ?? ''

  const columns = useMemo(
    () => [
      {
        accessorKey: 'created_at',
        header: t('Time'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
          <span className='text-muted-foreground text-xs tabular-nums'>
            {formatTimestamp(row.original.created_at)}
          </span>
        ),
      },
      {
        accessorKey: 'inviter_name',
        header: t('Inviter'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
          <span className='text-xs'>
            {row.original.inviter_name || '-'}
            <span className='text-muted-foreground ms-1 font-mono text-[10px]'>
              #{row.original.inviter_id}
            </span>
          </span>
        ),
      },
      {
        accessorKey: 'invitee_name',
        header: t('Invitee'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
          <span className='text-xs'>
            {row.original.invitee_name || '-'}
            <span className='text-muted-foreground ms-1 font-mono text-[10px]'>
              #{row.original.invitee_id}
            </span>
          </span>
        ),
      },
      {
        accessorKey: 'consume_quota',
        header: t('Consumed'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
          <span className='tabular-nums'>
            {formatQuota(row.original.consume_quota)}
          </span>
        ),
      },
      {
        accessorKey: 'ratio',
        header: t('Rebate ratio'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
          <span className='text-muted-foreground tabular-nums'>
            {row.original.ratio}%
          </span>
        ),
      },
      {
        accessorKey: 'rebate_quota',
        header: t('Rebate'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
          <span className='tabular-nums'>
            {formatQuota(row.original.rebate_quota)}
          </span>
        ),
      },
      {
        accessorKey: 'reversed_quota',
        header: t('Reversed'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
          <span className='text-muted-foreground tabular-nums'>
            {formatQuota(row.original.reversed_quota)}
          </span>
        ),
      },
      {
        accessorKey: 'status',
        header: t('Status'),
        cell: ({ row }: { row: { original: AdminRebate } }) => (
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
      ...AFF_QUERY_KEYS.adminRebates,
      pagination.pageIndex + 1,
      pagination.pageSize,
      statusFilter,
      inviterId,
      inviteeId,
    ],
    queryFn: async () => {
      const result = requireServerSuccess(
        await getAdminRebates({
          page: pagination.pageIndex + 1,
          pageSize: pagination.pageSize,
          status: statusFilter,
          inviterId,
          inviteeId,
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

  const statusOptions = REBATE_STATUSES.map((status) => ({
    label: t(REBATE_STATUS_LABELS[status]),
    value: status,
  }))

  const applyIdFilter = () => {
    setInviterId(Number(inviterInput) > 0 ? Number(inviterInput) : undefined)
    setInviteeId(Number(inviteeInput) > 0 ? Number(inviteeInput) : undefined)
    setPagination((previous) => ({ ...previous, pageIndex: 0 }))
  }

  return (
    <DataTablePage
      table={table}
      columns={columns}
      isLoading={isLoading}
      isFetching={isFetching}
      hideMobile
      paginationInFooter={false}
      emptyTitle={t('No rebate records')}
      emptyDescription={t(
        'Rebates appear here after invitees consume the service.'
      )}
      skeletonKeyPrefix='aff-admin-rebates-skeleton'
      toolbarProps={{
        customSearch: (
          <div className='flex flex-wrap items-center gap-2'>
            <Input
              value={inviterInput}
              inputMode='numeric'
              placeholder={t('Inviter ID')}
              aria-label={t('Inviter ID')}
              className='h-8 w-28 text-xs'
              onChange={(event) => setInviterInput(event.target.value)}
            />
            <Input
              value={inviteeInput}
              inputMode='numeric'
              placeholder={t('Invitee ID')}
              aria-label={t('Invitee ID')}
              className='h-8 w-28 text-xs'
              onChange={(event) => setInviteeInput(event.target.value)}
            />
            <Button
              variant='outline'
              size='sm'
              className='h-8 text-xs'
              onClick={applyIdFilter}
            >
              {t('Filter')}
            </Button>
          </div>
        ),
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
