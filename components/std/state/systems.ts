import { raise, system } from "bellweather"
import { StateChanged, StateMachine, Transition } from "bellweather/components"

// The one place a StateMachine's current state changes. A world refuses a
// transition with a system ahead of this one in the chain for transition
// (chains.textproto) that doesn't call next.
system("transition", { on: Transition, at: StateMachine }, (self, e) => {
  const label = e.machine ? `${self}'s ${e.machine} state machine` : `${self}'s state machine`
  const named = self.getComponents(StateMachine).filter(m => m.name == e.machine)
  if (named.length != 1) {
    throw new Error(`transition ${e.trigger}: ${self} has ${named.length} state machines named "${e.machine}", not one`)
  }
  const m = named[0]
  const ways = m.transitions.filter(t => t.trigger == e.trigger)
  if (ways.length == 0) {
    throw new Error(`transition ${e.trigger}: ${label} has no transition with that trigger`)
  }
  const was = m.current || m.states[0]?.name || ""
  const way = ways.find(t => t.from.length == 0 || t.from.includes(was))
  if (way == undefined || way.to == was) {
    return
  }
  m.current = way.to
  raise(StateChanged, self, { machine: e.machine, was, to: way.to, trigger: e.trigger })
})
