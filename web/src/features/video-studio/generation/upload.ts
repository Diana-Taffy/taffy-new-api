import { useAuthStore } from '@/stores/auth-store'

import { uploadStudioAsset } from '../api'
import { getModel } from './catalog'
import { useActive } from './stores/active'

export async function uploadMedia(file: File): Promise<{ url: string }> {
  const account = useAuthStore.getState().auth.user?.id
  if (!account) throw new Error('Session expired!')
  const entry = getModel(useActive.getState().model)
  if (!entry.id) throw new Error('先选择模型再添加素材。')
  if (!entry.group) throw new Error('先选择模型再添加素材。')
  const url = await uploadStudioAsset(file, entry.group)
  return { url }
}
