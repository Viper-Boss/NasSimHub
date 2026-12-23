import {it,expect,vi,afterEach} from 'vitest'
import {mount,flushPromises} from '@vue/test-utils'
import {createI18n} from 'vue-i18n'
import {createHash,webcrypto} from 'node:crypto'
import Transport from '../src/components/RustSimHubTransport.vue'

const {request,fetchPackage,submit}=vi.hoisted(()=>({request:vi.fn(),fetchPackage:vi.fn(),submit:vi.fn()}))
vi.mock('../src/api/client',()=>({fixtureMode:false,writeJSON:request,fetchStickRelease:fetchPackage,submitStickPackage:submit}))
vi.mock('../src/state/confirmation',()=>({requestConfirmation:vi.fn()}))
afterEach(()=>{vi.resetAllMocks();vi.unstubAllGlobals()})

it.each(['empty','bad digest','verified'])('release selection is opt-in and never submits automatically: %s',async mode=>{
  vi.stubGlobal('crypto',webcrypto)
  const bytes='RSHAPP01'+'0'.repeat(100)
  const hex=createHash('sha256').update(bytes).digest('hex')
  const pkg={tag:'v1.2.3',key:'123-'+hex,name:'app.rshapp',size:bytes.length,digest:'sha256:'+hex}
  request.mockImplementation(async(_path,_method,input)=>input.action==='list'
    ?{devices:[{id:'fixture',paths:{},online:false,resources:{}}]}
    :{packages:mode==='empty'?[]:[pkg]})
  fetchPackage.mockResolvedValue(new Blob([mode==='bad digest'?bytes.slice(0,-1)+'1':bytes]))
  const view=mount(Transport,{global:{plugins:[createI18n({legacy:false,locale:'en-US'})]}})
  try{
    await flushPromises()
    const remote=()=>request.mock.calls.filter(call=>!String(call[0]).endsWith('/auto-update'))
    expect(remote()).toHaveLength(1)
    expect(request.mock.calls.filter(call=>!remote().includes(call)).every(call=>call[2].action==='status')).toBe(true)
    await view.get('.check-releases').trigger('click')
    await flushPromises()
    expect(remote().at(-1)?.[2]).toEqual({action:'release_list'})
    expect(fetchPackage).not.toHaveBeenCalled()
    if(mode==='empty'){
      expect(view.text()).toContain('No eligible stable packages')
      expect(view.get('input[type=file]').attributes('disabled')).toBeUndefined()
    }else{
      await view.get('.get-release').trigger('click')
      await vi.waitFor(()=>expect(view.text()).toContain(mode==='verified'?'File digest matched':'Could not check releases'))
      expect(fetchPackage.mock.calls[0]?.[0]).toBe(pkg.key)
      expect(view.text().includes('Selected package')).toBe(mode==='verified')
    }
    expect(submit).not.toHaveBeenCalled()
  }finally{view.unmount()}
})
