import {expect,it,vi} from 'vitest'
import {companion, initializeCompanion, installCompanion} from '../src/state/companion'

it('distinguishes accepting the prompt from successful installation', async()=>{
  initializeCompanion()
  const prompt=vi.fn(async()=>{})
  const request=Object.assign(new Event('beforeinstallprompt',{cancelable:true}),{
    prompt, userChoice:Promise.resolve({outcome:'accepted'})
  })
  window.dispatchEvent(request)
  expect(request.defaultPrevented).toBe(true)
  await installCompanion()
  expect(companion.accepted).toBe(true)
  expect(companion.installed).toBe(false)
  await installCompanion()
  expect(prompt).toHaveBeenCalledOnce()
  window.dispatchEvent(new Event('appinstalled'))
  expect(companion.installed).toBe(true)
  expect(companion.accepted).toBe(false)
})
