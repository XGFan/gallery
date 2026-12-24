import './App.css'
import Viewer from "./Viewer";
import { createBrowserRouter, RouterProvider, useLocation } from "react-router-dom";
import axios from "axios";
import { Album, customEncodeURI, DEFAULT_PAGE_SIZE, generatePath, resp2Image } from "./dto";
import type { MediaPage, Mode } from "./dto";
import RootLayout from "./layouts/RootLayout.tsx";



function ViewerWithKey() {
  const location = useLocation();
  return <Viewer key={location.pathname + location.search} />
}

function parseMode(raw: string | null): Mode {
  if (raw === 'album' || raw === 'image' || raw === 'random') {
    return raw
  }
  // Legacy ?mode=explore bookmarks and unknown modes fall back to album.
  return 'album'
}

const router = createBrowserRouter([
  {
    path: "*",
    element: <RootLayout>
      <ViewerWithKey />
    </RootLayout>,
    loader: async ({ request, params }) => {
      const searchParams = new URL(request.url).searchParams;
      const mode = parseMode(searchParams.get("mode"))
      const url = customEncodeURI((params['*'] ?? ''))

      if (mode === 'image') {
        const resp = await axios.get<MediaPage>(`/api/media/${url}?limit=${DEFAULT_PAGE_SIZE}&offset=0`, {});
        const images = resp2Image(resp.data, 'media');
        const total = typeof resp.data?.total === 'number' ? resp.data.total : images.length;
        return {
          module: 'viewer',
          data: new Album(mode, generatePath(url), images, total)
        }
      }

      if (mode === 'random') {
        const resp = await axios.get(`/api/random/${url}?count=${DEFAULT_PAGE_SIZE}&type=image`, {});
        const images = resp2Image(resp.data as never, 'random');
        return {
          module: 'viewer',
          data: new Album(mode, generatePath(url), images)
        }
      }

      const resp = await axios.get(`/api/album/${url}`, {});
      const images = resp2Image(resp.data as never, 'album');
      return {
        module: 'viewer',
        data: new Album(mode, generatePath(url), images)
      }
    }
  }
])
  ;

function App() {
  return <RouterProvider router={router} />
}

export default App
