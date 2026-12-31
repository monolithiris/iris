// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// registerCollisionAnimation gives STUStatescriptStateScriptedPathdataInvalidate (the collision animation; its pushes are followed by mapobjs/runner.go
// noteCollision) its begin: stock slot 23 evaluates m_buildWithCurrentPose, keeps the answer on the
// animation component (+0x74) and, when it holds, marks the entity dirty and finishes the state at once (vt+0x138 with
// 0) instead of pushing its alias.
func registerCollisionAnimation(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &collisionAnimation{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateScriptedPathdataInvalidate)
}

type collisionAnimation struct{ runtime.Base }

func (c *collisionAnimation) OnBegin() {
	if expr.Truthy(c.EvalField(stuname.M_buildWithCurrentPose, false)) {
		c.RequestFinish(0)
	}
}
