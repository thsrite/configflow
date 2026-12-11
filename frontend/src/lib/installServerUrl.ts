import { serverDomainApi } from '@/api'

export async function installServerUrl(): Promise<string> {
  const { data } = await serverDomainApi.get()
  return data.server_domain?.trim() || window.location.origin
}
