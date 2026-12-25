package command

import "github.com/0xc0de1ab/muhan/internal/world/model"

const ContextDeathFinalizerKey = "game.deathFinalizer"

type monsterDeathFinalizeWorld interface {
	FinalizeMonsterDeath(model.CreatureID) (bool, error)
}

func deathFinalizerFromContext(ctx *Context) AttackDeathFinalizer {
	if ctx == nil || ctx.Values == nil {
		return nil
	}
	if fn, ok := ctx.Values[ContextDeathFinalizerKey].(AttackDeathFinalizer); ok {
		return fn
	}
	return nil
}

func finalizeMonsterDeathWithOptionalFinalizer(ctx *Context, world monsterDeathFinalizeWorld, finalizer AttackDeathFinalizer, attacker, victim model.Creature) error {
	if finalizer == nil {
		finalizer = deathFinalizerFromContext(ctx)
	}
	if finalizer != nil {
		return finalizer(ctx, attacker, victim)
	}
	_, err := world.FinalizeMonsterDeath(victim.ID)
	return err
}

type playerDeathFinalizeWorld interface {
	PlayerDeath(model.PlayerID, model.CreatureID) error
}

func finalizePlayerDeathWithOptionalHook(world any, victim model.Creature, attackerID model.CreatureID) error {
	if victim.PlayerID.IsZero() {
		return nil
	}
	finalizer, ok := world.(playerDeathFinalizeWorld)
	if !ok || finalizer == nil {
		return nil
	}
	return finalizer.PlayerDeath(victim.PlayerID, attackerID)
}
