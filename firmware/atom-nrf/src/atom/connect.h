#ifndef ATOM_CONNECT_H
#define ATOM_CONNECT_H

/*
 * Atom Connect: Thread nodes (Xenons) reach the Atom server through a
 * gateway (an Argon) on the same Thread network.
 *
 *   discovery  node -> ff03::1 udp/4790  {"type":"discover"}
 *              gateway -> node            {"type":"gateway"}  (source = gateway)
 *   session    node -> gateway tcp/4790, one JSON frame per line:
 *              node:    {"type":"node.hello","node":"<id>","token":"<device token>"}
 *              gateway: {"type":"connected",...} once the server accepts the token
 *              then ordinary Atom frames both ways, unchanged.
 *
 * The gateway relays each session over its own WebSocket as node.attach /
 * node.frame, so every node is its own device on the server.
 */

#define ATOM_CONNECT_PORT 4790
#define ATOM_CONNECT_MAX_LINE 2048

#endif
