// MTProto wire-level envelope declarations omitted or commented out in mtproto.tl.
rpc_result#f35c6d01 req_msg_id:long result:string = RpcResult;
msg_container#73f1f8dc messages:vector<%Message> = MessageContainer;
msg_copy#e06046b2 orig_message:Message = MessageCopy;
gzip_packed#3072cfa1 packed_data:string = GzipPacked;
