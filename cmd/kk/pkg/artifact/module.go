/*
 Copyright 2021 The KubeSphere Authors.

 Licensed under the Apache License, Version 2.0 (the "License");
 you may not use this file except in compliance with the License.
 You may obtain a copy of the License at

     http://www.apache.org/licenses/LICENSE-2.0

 Unless required by applicable law or agreed to in writing, software
 distributed under the License is distributed on an "AS IS" BASIS,
 WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 See the License for the specific language governing permissions and
 limitations under the License.
*/

package artifact

import (
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
)

type RepositoryModule struct {
	common.ArtifactModule
}

func (r *RepositoryModule) Init() {
	r.Name = "RepositoryModule"
	r.Desc = "Get OS repository ISO file"

	download := &task.LocalTask{
		Name:    "DownloadISOFile",
		Desc:    "Download iso file into work dir",
		Prepare: new(EnableDownload),
		Action:  new(DownloadISOFile),
	}

	localCopy := &task.LocalTask{
		Name:   "LocalCopy",
		Desc:   "Copy local iso file into artifact dir",
		Action: new(LocalCopy),
	}

	r.Tasks = []task.Interface{
		download,
		localCopy,
	}
}

type ArchiveModule struct {
	common.ArtifactModule
}

func (a *ArchiveModule) Init() {
	a.Name = "ArtifactArchiveModule"
	a.Desc = "Archive the dependencies"

	archive := &task.LocalTask{
		Name:   "ArchiveDependencies",
		Desc:   "Archive the dependencies",
		Action: new(ArchiveDependencies),
	}

	a.Tasks = []task.Interface{
		archive,
	}
}

type UnArchiveModule struct {
	common.KubeModule
	Skip bool
}

func (u *UnArchiveModule) IsSkip() bool {
	return u.Skip
}

func (u *UnArchiveModule) Init() {
	u.Name = "UnArchiveArtifactModule"
	u.Desc = "Extract the ANI offline package"

	md5Check := &task.LocalTask{
		Name:   "CheckArtifactMd5",
		Desc:   "Verify the MD5 checksum of the ANI offline package",
		Action: new(Md5Check),
	}

	unArchive := &task.LocalTask{
		Name:    "UnArchiveArtifact",
		Desc:    "Extract the ANI offline package",
		Prepare: &Md5AreEqual{Not: true},
		Action:  new(UnArchive),
	}

	createMd5File := &task.LocalTask{
		Name:    "CreateArtifactMd5File",
		Desc:    "Write the MD5 checksum of the ANI offline package",
		Prepare: &Md5AreEqual{Not: true},
		Action:  new(CreateMd5File),
	}

	u.Tasks = []task.Interface{
		md5Check,
		unArchive,
		createMd5File,
	}
}

// ANIMaterialsModule stages existing ANI installation materials before the
// normal 3.1 archive task.
type ANIMaterialsModule struct {
	common.ArtifactModule
	Skip bool
}

func (m *ANIMaterialsModule) IsSkip() bool { return m.Skip }
func (m *ANIMaterialsModule) Init() {
	m.Name, m.Desc = "ANIMaterialsModule", "Collect ANI chart and YAML materials"
	m.Tasks = []task.Interface{&task.LocalTask{Name: "CollectANIMaterials", Action: new(collectANIMaterials)}}
}
