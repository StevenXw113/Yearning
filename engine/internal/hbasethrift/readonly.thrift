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
// Yearning read-only projection of Apache HBase rel/2.5.11 thrift2/hbase.thrift.
// Keep original method names, field IDs and wire types. Unsupported fields are skipped.
namespace go hbasethrift
struct TTableName { 1: optional binary ns, 2: required binary qualifier }
struct TFamily { 1: required binary name, 10: optional i32 maxVersions, 13: optional i32 timeToLive }
struct TDescriptor { 1: required TTableName tableName, 2: optional list<TFamily> columns }
struct TColumn { 1: required binary family, 2: optional binary qualifier }
struct TCell { 1: required binary family, 2: required binary qualifier, 3: required binary value, 4: optional i64 timestamp }
struct TResult { 1: optional binary row, 2: required list<TCell> columnValues, 3: optional bool stale, 4: optional bool partial }
struct TGet { 1: required binary row, 2: optional list<TColumn> columns, 5: optional i32 maxVersions }
struct TScan { 1: optional binary startRow, 2: optional binary stopRow, 3: optional list<TColumn> columns, 5: optional i32 maxVersions, 15: optional i32 limit }
exception TIOError { 1: optional string message }
service Gateway {
 list<TTableName> getTableNamesByNamespace(1: string name) throws (1: TIOError io),
 TDescriptor getTableDescriptor(1: TTableName table) throws (1: TIOError io),
 TResult get(1: binary table, 2: TGet tget) throws (1: TIOError io),
 list<TResult> getScannerResults(1: binary table, 2: TScan tscan, 3: i32 numRows) throws (1: TIOError io)
}
