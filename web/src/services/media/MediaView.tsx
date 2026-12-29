import { useEffect } from 'react'
import { OutboxView } from '../../outbox/OutboxView'
import { Composer } from './Composer'
import { attach, outbox } from './store'

export default function MediaView() {
  useEffect(attach, [])
  return (
    <OutboxView title="Голос и кружки" hint="Сначала выберите файл." outbox={outbox}>
      <Composer />
    </OutboxView>
  )
}
