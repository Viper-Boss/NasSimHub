import { expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import CallScreening from '../src/components/CallScreening.vue'
import SelectControl from '../src/components/SelectControl.vue'
import { defaults } from '../src/api/hubOps'

vi.mock('../src/api/client', () => ({fixtureMode:false}))
vi.mock('../src/api/hubExtras', () => ({hubBase:'/api/v1/settings/hub'}))

it('keeps lookups and rejection separate, allows removing marks and revoking remote consent', async () => {
  const { screening: base, assistant } = defaults()
  const rules = reactive(base)
  expect(assistant || rules.lookup || rules.rejectRemote || rules.rejectLocal).toBe(false)
  const view = mount(CallScreening, {
    props: {modelValue:rules,ready:false},
    global:{plugins:[createI18n({legacy:false,locale:'zh-CN'})]}
  })
  try {
    await view.get('textarea').setValue('5551234\n+15555555')
    expect(rules.directory).toEqual(['5551234','+15555555'])
    await view.get('button').trigger('click')
    await view.get('input[type=tel]').setValue('5554321')
    view.getComponent(SelectControl).vm.$emit('update:modelValue','fraud')
    expect(rules.marks).toEqual([{number:'5554321',kind:'fraud'}])
    await view.get('.mark .text-button').trigger('click')
    expect(rules.marks).toEqual([])
    expect(view.findAll('input[type=checkbox]')[1]!.attributes('disabled')).toBeDefined()
    await view.setProps({ready:true})
    await view.findAll('input[type=checkbox]')[1]!.setValue(true)
    expect(rules.rejectRemote).toBe(false)
    await view.findAll('input[type=checkbox]')[2]!.setValue(true)
    expect(rules.rejectRemote).toBe(true)
    await view.findAll('input[type=checkbox]')[1]!.setValue(false)
    expect(rules.lookup || rules.rejectRemote).toBe(false)
    expect(view.findAll('input[type=checkbox]')).toHaveLength(2)
  } finally {view.unmount()}
})
