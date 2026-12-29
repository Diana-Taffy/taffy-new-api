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
import { Badge } from '@/components/ui/badge'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getAffWithdrawals } from '../api'
import {
  AFF_QUERY_KEYS,
  WITHDRAWAL_STATUS_LABELS,
  WITHDRAW_METHOD_LABELS,
} from '../constants'
import type { AffWithdrawal, WithdrawalStatus } from '../types'

const STATUS_BADGE_VARIANT: Record<
  WithdrawalStatus,
  'default' | 'secondary' | 'destructive' | 'outline'
> = {
  pending: 'secondary',
  approved: 'outline',
  paid: 'default',
  rejected: 'destructive',
}

/** The current user's withdrawal requests. */
export function WithdrawalTable() {
  const { t } = useTranslation()
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })

  const columns = useMemo(
    () => [
      {
        accessorKey: 'created_at',
        header: t('Applied at'),
        cell: ({ row }: { row: { original: AffWithdrawal } }) => (
          <span className='text-muted-foreground text-xs tabular-nums'>
            {formatTimestamp(row.original.created_at)}
          </span>
        ),
      },
      {
        accessorKey: 'method',
        header: t('Withdrawal method'),
        cell: ({ row }: { row: { original: AffWithdrawal } }) => (
          <span className='text-xs'>
            {t(WITHDRAW_METHOD_LABELS[row.original.method])}
          </span>
        ),
      },
      {
        accessorKey: 'quota',
        header: t('Amount'),
        cell: ({ row }: { row: { original: AffWithdrawal } }) => (
          <span className='tabular-nums'>
            {formatQuota(row.original.quota)}
          </span>
        ),
      },
      {
        accessorKey: 'status',
        header: t('Status'),
        cell: ({ row }: { row: { original: AffWithdrawal } }) => (
          <Badge variant={STATUS_BADGE_VARIANT[row.original.status]}>
            {t(WITHDRAWAL_STATUS_LABELS[row.original.status])}
          </Badge>
        ),
      },
      {
        accessorKey: 'admin_remark',
        header: t('Review note'),
        cell: ({ row }: { row: { original: AffWithdrawal } }) => (
          <span className='text-muted-foreground line-clamp-2 text-xs'>
            {row.original.admin_remark || '-'}
          </span>
        ),
      },
    ],
    [t]
  )

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      ...AFF_QUERY_KEYS.withdrawals,
      pagination.pageIndex + 1,
      pagination.pageSize,
    ],
    queryFn: async () => {
      const result = requireServerSuccess(
        await getAffWithdrawals({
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
      emptyTitle={t('No withdrawal requests yet')}
      emptyDescription={t(
        'Apply for a withdrawal once your rebate balance reaches the minimum amount.'
      )}
      skeletonKeyPrefix='aff-withdrawals-skeleton'
    />
  )
}
