import { beforeEach, describe, expect, it, vi } from 'vitest'
import { create } from '../keys'

const { post } = vi.hoisted(() => ({ post: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { post } }))

describe('API key creation', () => {
  beforeEach(() => post.mockReset().mockResolvedValue({ data: { id: 1 } }))

  it('posts the complete ordered binding and mirrors the first ID for legacy readers', async () => {
    await create('Example', [9, 3, 7], undefined, ['192.0.2.1'], [], 10, 30, { rate_limit_5h: 5 })
    expect(post).toHaveBeenCalledWith('/keys', {
      name: 'Example', group_ids: [9, 3, 7], group_id: 9,
      ip_whitelist: ['192.0.2.1'], quota: 10, expires_in_days: 30, rate_limit_5h: 5,
    })
  })

  it('keeps a legacy scalar caller equivalent to a single selected group', async () => {
    await create('Example', 9)
    expect(post).toHaveBeenCalledWith('/keys', { name: 'Example', group_ids: [9], group_id: 9 })
  })
})
