// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package driver runs a player's hero body on the server and writes the statescript frames that keep the owning
// client's prediction.
//
// The client predicts its own body: it runs the networked nodes of the body's instances from its own input and
// records undo history per command frame. It does not run the server's part (the Entries of instances the server made,
// the instances' first states), and it rolls back whatever the server does not confirm. So the server runs the same
// graphs from the same input (package runtime) and sends, for every command frame K it has processed, an owner frame
// with C = 1 and CmFD = K: everything that differs from what the client last confirmed, and every instance's pending
// timers.
//
// Frames, in order:
// 1. the body's create (match);
// 2. a plain full frame (H = 0): every instance and every variable, every state off. It goes in the queue behind the
// create, before the create's acknowledgement (BodyScript.Created). The client binds its own instances 1..N and makes
// the server's (the weapon manager, the weapons, the SubScript children);
// 3. at the next command frame K past the full frame's packet frame, not waiting for its acknowledgement: an owner delta
// with C = 0: every state that is on, the variables that have bindings, the timers. Owner mode starts here;
// 4. after the full frame's acknowledgement and SettleFrames, an owner delta with C = 1 for every new K.
//
// An entity that is no body (Config.Initial, the hero select controller) differs in step 4: its owner's input predicts nothing.
// A C = 1 makes the client roll back and simulate again, and until that is done it neither creates nor deletes cosmetic
// entities. So such an entity gets C = 1 only for changes that the server made by its own stepping, never for what the
// component was told (a message, the match, the world); what those frames changed goes again, with C = 0, around the frame at
// which the client undoes its own records of it (rollback.go).
//
// A delta always describes the change since the last chunk the client acknowledged, plus everything the chunks sent
// after it carried, which the client may have applied: no lost datagram has to be sent again. An instance that was made in such
// a chunk and is gone again is told gone by its id alone, whether or not the client has it.
//
// The match layer runs each hero's body with this package. The settings the two share are bodyscript.Settings
// (internal/game/bodyscript): server switches that the local admin surface sets, read through the lookup a match is given when it
// is made.
//
// The answers to config vars about the body itself (its pose, its axes) are BodyWorld methods in natives_*.go, the same
// for every graph: they use the world's state and so cannot move to another package without exporting it.
package driver
