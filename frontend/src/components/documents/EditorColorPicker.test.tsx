import {render,screen,cleanup,fireEvent,within} from '@testing-library/react'
import {afterEach,it,expect,vi} from 'vitest'
import EditorColorPicker from './EditorColorPicker'
afterEach(()=>{cleanup();vi.unstubAllGlobals()})
it('labels a mixed selection separately from a preserved gradient',()=>{
 const view=render(<EditorColorPicker label="Selección" value={null} mixed onChange={()=>{}}/>)
 expect(screen.getByRole('button',{name:'Selección'})).toHaveAccessibleDescription('Varios colores')
 expect(screen.getByText('Varios colores')).toBeVisible()
 expect(screen.queryByText('Degradado existente')).toBeNull()
 view.rerender(<EditorColorPicker label="Selección" value={{type:'linear'}} onChange={()=>{}}/>)
 expect(screen.getByRole('button',{name:'Selección'})).toHaveAccessibleDescription('Degradado existente')
 expect(screen.getByText('Degradado existente')).toBeVisible()
})

it('mantiene el nombre del control y comunica solo el valor actual de cada selector',()=>{
 vi.stubGlobal('ResizeObserver',class{observe(){}disconnect(){}})
 const change = vi.fn()
 const renderPickers = (color: string) => <>
   <EditorColorPicker label="Color de página" value={color} onChange={change}/>
   <EditorColorPicker label="Color del contorno" value="transparent" onChange={change}/>
 </>
 const view = render(renderPickers('#ffFDfa'))
 const page = screen.getByRole('button',{name:'Color de página'})
 const stroke = screen.getByRole('button',{name:'Color del contorno'})
 expect(page).toHaveAccessibleDescription('#FFFDFA')
 expect(stroke).toHaveAccessibleDescription('Sin relleno')
 fireEvent.click(page)
 const picker = within(screen.getByRole('dialog',{name:'Color de página'}))
 expect(picker.getByRole('button',{name:'Aplicar'})).toHaveClass('bg-emerald-700','text-white')
 fireEvent.click(picker.getByRole('button',{name:'#D97706'}))
 expect(change).toHaveBeenCalledWith('#D97706')
 view.rerender(renderPickers('#D97706'))
 expect(page).toHaveAccessibleName('Color de página')
 expect(page).toHaveAccessibleDescription('#D97706')
 expect(stroke).toHaveAccessibleDescription('Sin relleno')
})
