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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnFiltersState, PaginationState } from '@tanstack/react-table'
import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { DataTablePage, useDataTable } from '@/components/data-table'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  deleteAdminWithdrawal,
  getAdminWithdrawals,
} from '@/features/invite/api'
import {
  AFF_QUERY_KEYS,
  WITHDRAWAL_STATUSES,
  WITHDRAWAL_STATUS_LABELS,
  WITHDRAW_METHOD_LABELS,
} from '@/features/invite/constants'
import type {
  AdminWithdrawal,
  WithdrawalStatus,
} from '@/features/invite/types'

const STATUS_BADGE_VARIANT: Record<
  WithdrawalStatus,
  'default' | 'secondary' | 'destructive' | 'outline'
> = {
  pending: 'secondary',
  approved: 'outline',
  paid: 'default',
  rejected: 'destructive',
}

interface WithdrawalsTableProps {
  refreshToken: number
  onReview: (withdrawal: AdminWithdrawal) => void
}

/** Review queue of withdrawal requests. */
export function WithdrawalsTable(props: WithdrawalsTableProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [deleting, setDeleting] = useState<AdminWithdrawal | null>(null)
  const [isDeleting, setIsDeleting] = useState(false)
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([])
  const statusFilter =
    (columnFilters.find((filter) => filter.id === 'status')?.value as
      | string[]
      | undefined)?.[0] ?? ''

  const columns = [
    {
      accessorKey: 'username',
      header: t('Applicant'),
      cell: ({ row }: { row: { original: AdminWithdrawal } }) => (
        <span className='text-xs'>
          {row.original.username || `#${row.original.user_id}`}
        </span>
      ),
    },
    {
      accessorKey: 'quota',
      header: t('Amount'),
      cell: ({ row }: { row: { original: AdminWithdrawal } }) => (
        <span className='tabular-nums'>
          {formatQuota(row.original.quota)}
        </span>
      ),
    },
    {
      accessorKey: 'method',
      header: t('Withdrawal method'),
      cell: ({ row }: { row: { original: AdminWithdrawal } }) => (
        <span className='text-xs'>
          {t(WITHDRAW_METHOD_LABELS[row.original.method])}
        </span>
      ),
    },
    {
      accessorKey: 'status',
      header: t('Status'),
      cell: ({ row }: { row: { original: AdminWithdrawal } }) => (
        <Badge variant={STATUS_BADGE_VARIANT[row.original.status]}>
          {t(WITHDRAWAL_STATUS_LABELS[row.original.status])}
        </Badge>
      ),
    },
    {
      accessorKey: 'created_at',
      header: t('Applied at'),
      cell: ({ row }: { row: { original: AdminWithdrawal } }) => (
        <span className='text-muted-foreground text-xs tabular-nums'>
          {formatTimestamp(row.original.created_at)}
        </span>
      ),
    },
    {
      id: 'actions',
      header: '',
      cell: ({ row }: { row: { original: AdminWithdrawal } }) => (
        <div className='flex items-center justify-end gap-1.5'>
          <Button
            variant='outline'
            size='sm'
            className='h-7 text-xs'
            onClick={() => props.onReview(row.original)}
          >
            {t('Review')}
          </Button>
          {/* Only settled requests can go: pending ones own quota, approved ones
              are already on their way out. */}
          {row.original.status === 'paid' ||
          row.original.status === 'rejected' ? (
            <Button
              variant='ghost'
              size='icon'
              className='text-destructive hover:bg-destructive/10 size-7'
              aria-label={t('Delete record')}
              title={t('Delete record')}
              onClick={() => setDeleting(row.original)}
            >
              <Trash2 className='size-3.5' />
            </Button>
          ) : null}
        </div>
      ),
    },
  ]

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      ...AFF_QUERY_KEYS.adminWithdrawals,
      pagination.pageIndex + 1,
      pagination.pageSize,
      statusFilter,
      props.refreshToken,
    ],
    queryFn: async () => {
      const result = requireServerSuccess(
        await getAdminWithdrawals({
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

  const handleDelete = async () => {
    if (!deleting) return
    setIsDeleting(true)
    try {
      // The record is soft-deleted on the server; no balance is refunded.
      requireServerSuccess(await deleteAdminWithdrawal(deleting.id))
      toast.success(t('Record deleted'))
      setDeleting(null)
      await queryClient.invalidateQueries({
        queryKey: AFF_QUERY_KEYS.adminWithdrawals,
      })
    } catch (error) {
      handleServerError(error, t('Delete failed'))
    } finally {
      setIsDeleting(false)
    }
  }

  const statusOptions = WITHDRAWAL_STATUSES.map((status) => ({
    label: t(WITHDRAWAL_STATUS_LABELS[status]),
    value: status,
  }))

  return (
    <>
      <DataTablePage
      table={table}
      columns={columns}
      isLoading={isLoading}
      isFetching={isFetching}
      hideMobile
      paginationInFooter={false}
      pinnedColumns={[{ columnId: 'actions', side: 'right' }]}
      emptyTitle={t('No withdrawal requests')}
      emptyDescription={t(
        'Requests appear here as soon as an inviter applies for a withdrawal.'
      )}
      skeletonKeyPrefix='aff-review-skeleton'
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

      <AlertDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && !isDeleting && setDeleting(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Delete record')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                'Deleted records cannot be restored; settled amounts are unaffected.'
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={isDeleting}>
              {t('Cancel')}
            </AlertDialogCancel>
            <AlertDialogAction
              variant='destructive'
              disabled={isDeleting}
              onClick={(event) => {
                event.preventDefault()
                void handleDelete()
              }}
            >
              {isDeleting ? t('Deleting...') : t('Delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
