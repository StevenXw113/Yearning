/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
// Yearning change projection of Apache HBase rel/2.5.11 thrift2/hbase.thrift.
// See ../hbasethrift/{LICENSE,NOTICE,README.md} for provenance and regeneration.
include "../hbasethrift/readonly.thrift"
namespace go hbasechange
// Separate client interface: read requests never receive this service.
struct TPut { 1: required binary row, 2: required list<readonly.TCell> columnValues }
struct TVersion { 1: required binary family, 2: required binary qualifier, 3: required i64 timestamp }
struct TDelete { 1: required binary row, 2: required list<TVersion> columns, 4: required i32 deleteType }
service Changes {
 string getClusterId(),
 void put(1: binary table, 2: TPut tput) throws (1: readonly.TIOError io),
 void deleteSingle(1: binary table, 2: TDelete tdelete) throws (1: readonly.TIOError io),
 bool tableExists(1: readonly.TTableName table) throws (1: readonly.TIOError io),
 void createTable(1: readonly.TDescriptor desc, 2: list<binary> splitKeys) throws (1: readonly.TIOError io),
 void addColumnFamily(1: readonly.TTableName table, 2: readonly.TFamily column) throws (1: readonly.TIOError io)
}
