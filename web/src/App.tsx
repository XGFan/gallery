import './App.css'
import Viewer from "./Viewer";
import { createBrowserRouter, RouterProvider, useLocation } from "react-router-dom";
import axios from "axios";
import { Album, customEncodeURI, generatePath, MEDIA_PAGE_SIZE, Mode, resp2Image, shuffle } from "./dto";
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
      const requestMode = mode === 'image' ? 'media' : (mode === 'random' ? 'image' : 'album')
      const resp = await axios.get(`/api/${requestMode}/${url}${mode === 'image' ? `?limit=${MEDIA_PAGE_SIZE}` : ''}`, {});
      const images = resp2Image(resp.data as never, requestMode);
      if (mode === 'random') {
        // shuffle images
        shuffle(images)
      }
      return {
        module: 'viewer',
        data: new Album(mode, generatePath(url), images, mode === 'image' ? resp.data.total : undefined)
      }
    }
  }
])
  ;

function App() {
  return <RouterProvider router={router} />
}

export default App
