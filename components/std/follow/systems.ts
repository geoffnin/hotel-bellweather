import { type Entity, query, system, tell } from "bellweather"
import { Exit, Follow, Following, Moved, Player, Quit, Transited, Unfollow, World } from "bellweather/components"

function stopFollowing(p: Entity, why: string) {
  const leader = p.following?.leader
  if (leader == null) {
    return
  }
  p.detach(Following)
  tell(p, why.replace("{leader}", leader.name))
  tell(leader, `${p} stops following you.`)
}

system("follow", { on: Follow, at: Player }, (self, { by }) => {
  if (self.id == by.id) {
    if (by.following?.leader == null) {
      tell(by, "You can't follow yourself.")
      return
    }
    stopFollowing(by, "You stop following {leader}.")
    return
  }
  if (by.following?.leader?.id == self.id) {
    tell(by, `You are already following ${self}.`)
    return
  }
  stopFollowing(by, "You stop following {leader}.")
  by.attach(Following)
  by.following!.leader = self
  tell(by, `You start following ${self}.`)
  tell(self, `${by} starts following you.`)
  tell.here(by, `${by} starts following ${self}.`, { except: [by, self] })
})

// "unfollow", or "lose Ann": with no one named it stops whoever you are
// following; naming someone stops them following you.
system("unfollow", { on: Unfollow, at: Player }, (self, { by }) => {
  if (self.id == by.id) {
    if (by.following?.leader == null) {
      tell(by, "You aren't following anyone.")
      return
    }
    stopFollowing(by, "You stop following {leader}.")
    return
  }
  if (self.following?.leader?.id != by.id) {
    tell(by, `${self} isn't following you.`)
    return
  }
  stopFollowing(self, `${by} slips away from you.`)
  tell(by, `You slip away from ${self}.`)
})

// A follower who goes anywhere by their own command stops following.
system("go alone", { on: Moved, at: Following }, (self, { by, via }) => {
  if (by?.id == self.id && via != null) {
    stopFollowing(self, "You stop following {leader}.")
  }
})

// A player who goes through an exit takes their followers who were in the
// room with them, once the room they reach has seen them arrive. One who
// can't follow stays, still following, and catches up next time they are
// together.
system("lead", { on: Transited, at: Exit }, (self, { thing, was, to }) => {
  if (thing == null || was == null || to == null || !thing.has(Player)) {
    return
  }
  for (const f of query(Following, Player)) {
    if (f.following.leader?.id != thing.id || f.holder?.id != was.id) {
      continue
    }
    tell(f, `You follow ${thing}.`, { stream: "command" })
    try {
      f.moveTo(to, self)
    } catch {
      tell(f, `You can't follow ${thing} there.`)
    }
  }
})

// Leaving the game lets go of everyone on either end.
system("let go", { on: Quit, at: World }, (_self, { by }) => {
  if (by == null) {
    return
  }
  if (by.has(Following)) {
    by.detach(Following)
  }
  for (const f of query(Following)) {
    if (f.following.leader?.id == by.id) {
      f.detach(Following)
      tell(f, `You stop following ${by}.`)
    }
  }
})
