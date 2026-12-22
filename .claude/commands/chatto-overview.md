Please examine the codebase and give me a high-level overview of its structure and organization.

Please sort it into the following sections, answering the noted questions:

## ConnectRPC and realtime APIs

- Which services, RPCs and realtime events are public?
- Where do handlers enforce authorization and call domain services?
- What are the most important types and relationships in the schema?

# NATS messaging

- What streams, KV buckets and object stores do we have defined?
- What data do they hold, and how is that data structured?
- What is the structure of the application's subject space?

# Frontend

- How is the frontend application structured?
- What are the most important components and their responsibilities?
- How do they interact with the backend?
